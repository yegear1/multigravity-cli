import { SvelteSet } from 'svelte/reactivity';
import type { ApiClient } from '$lib/api/client';
import {
	addSwarmMember,
	applySwarmMember,
	archiveSwarmChannel,
	createSwarm,
	createSwarmChannel,
	deleteSwarm,
	getSwarm,
	getSwarmMessages,
	getSwarmMetrics,
	killSwarmMember,
	listSwarms,
	postSwarmMessage,
	updateSwarm,
	updateSwarmMember
} from '$lib/api/swarm';
import {
	countFailovers,
	extractSwarmIdFromEvent,
	isSwarmSseEvent,
	mergeMessages,
	sortSwarmMembers
} from '$lib/state/swarm';
import type {
	SSEEventPayload,
	SwarmAddMemberInput,
	SwarmApplyInput,
	SwarmApplyResult,
	SwarmBoardMessage,
	SwarmChannel,
	SwarmCreateInput,
	SwarmMemberCounts,
	SwarmMetrics,
	SwarmPlan,
	SwarmPostMessageInput,
	SwarmRoster,
	SwarmSummary,
	SwarmTab
} from '$lib/types';

const STORAGE_REPO_KEY = 'mg-desktop-swarm-repo';
const DEFAULT_PAGE_LIMIT = 50;
const HIGHLIGHT_MS = 1800;

const EMPTY_COUNTS: SwarmMemberCounts = {
	total: 0,
	waiting: 0,
	working: 0,
	stopped: 0,
	killed: 0
};

export class SwarmState {
	readonly api: ApiClient;

	repoPath = $state('');
	swarms = $state.raw<SwarmSummary[]>([]);
	selectedSwarmId = $state<string | null>(null);
	roster = $state.raw<SwarmRoster | null>(null);
	plan = $state.raw<SwarmPlan | null>(null);
	metrics = $state<SwarmMetrics | null>(null);
	head = $state(0);
	messages = $state.raw<SwarmBoardMessage[]>([]);
	etag = $state('');
	activeProfiles = $state.raw<string[]>([]);
	stalled = $state.raw<string[]>([]);
	memberCounts = $state<SwarmMemberCounts>({ ...EMPTY_COUNTS });

	loading = $state(false);
	loadingMore = $state(false);
	busy = $state(false);
	error = $state<string | null>(null);

	activeTab = $state<SwarmTab>('overview');
	channelFilter = $state('all');
	searchQuery = $state('');
	highlightedSeq = $state<number | null>(null);
	showKilled = $state(false);

	private highlightTimer: ReturnType<typeof setTimeout> | null = null;
	private disposed = false;

	selectedSummary = $derived(
		this.swarms.find((s) => s.id === this.selectedSwarmId) ?? null
	);

	channels = $derived.by<SwarmChannel[]>(() => {
		const raw = this.roster?.channels ?? this.selectedSummary?.channels ?? [];
		const seen = new SvelteSet<string>(['main']);
		const list: SwarmChannel[] = [{ name: 'main', archived: false }];
		for (const ch of raw) {
			if (!ch.name || seen.has(ch.name)) continue;
			seen.add(ch.name);
			list.push(ch);
		}
		return list;
	});

	filteredMessages = $derived.by<SwarmBoardMessage[]>(() => {
		const ch = this.channelFilter;
		const q = this.searchQuery.trim().toLowerCase();
		return this.messages.filter((msg) => {
			const msgChannel = msg.channel || 'main';
			if (ch !== 'all' && msgChannel !== ch) return false;
			if (!q) return true;
			const exec = msg.execution;
			const haystack = [
				msg.agent,
				msgChannel,
				msg.text,
				`#${msg.seq}`,
				exec?.profile ?? '',
				exec?.model ?? '',
				exec?.failover_from ?? '',
				exec?.failover_reason ?? ''
			]
				.join(' ')
				.toLowerCase();
			return haystack.includes(q);
		});
	});

	sortedMembers = $derived(sortSwarmMembers(this.roster?.members, this.showKilled));

	failoverCount = $derived(countFailovers(this.roster?.members));

	hasEarlierMessages = $derived(this.messages.length > 0 && this.messages[0].seq > 1);

	constructor(api: ApiClient) {
		this.api = api;
	}

	init(defaultRepoPath = ''): void {
		let saved = '';
		try {
			saved = globalThis.localStorage?.getItem(STORAGE_REPO_KEY) ?? '';
		} catch {
			saved = '';
		}
		const initial = (defaultRepoPath || saved).trim();
		if (initial) {
			this.repoPath = initial;
			void this.loadSwarms(true);
		}
	}

	destroy(): void {
		this.disposed = true;
		if (this.highlightTimer) {
			clearTimeout(this.highlightTimer);
			this.highlightTimer = null;
		}
	}

	private persistRepoPath(path: string): void {
		try {
			if (path) {
				globalThis.localStorage?.setItem(STORAGE_REPO_KEY, path);
			} else {
				globalThis.localStorage?.removeItem(STORAGE_REPO_KEY);
			}
		} catch {
			// Ignore storage errors
		}
	}

	async setRepoPath(nextPath: string): Promise<void> {
		const cleaned = nextPath.trim();
		this.repoPath = cleaned;
		this.persistRepoPath(cleaned);
		this.clearSelection();
		if (cleaned) {
			await this.loadSwarms(true);
		} else {
			this.swarms = [];
		}
	}

	private clearSelection(): void {
		this.selectedSwarmId = null;
		this.roster = null;
		this.plan = null;
		this.metrics = null;
		this.head = 0;
		this.messages = [];
		this.etag = '';
		this.activeProfiles = [];
		this.stalled = [];
		this.memberCounts = { ...EMPTY_COUNTS };
	}

	async loadSwarms(selectFirst = false): Promise<void> {
		const repo = this.repoPath.trim();
		if (!repo) {
			this.swarms = [];
			return;
		}
		this.loading = true;
		this.error = null;
		try {
			const list = await listSwarms(this.api, repo);
			if (this.disposed) return;
			this.swarms = list;
			const stillExists =
				this.selectedSwarmId && list.some((s) => s.id === this.selectedSwarmId);
			if (stillExists && this.selectedSwarmId) {
				await this.refreshDetail({ incremental: false });
			} else if (selectFirst && list.length > 0) {
				await this.selectSwarm(list[0].id);
			} else if (!stillExists) {
				this.clearSelection();
			}
		} catch (err) {
			if (this.disposed) return;
			this.error = err instanceof Error ? err.message : String(err);
		} finally {
			if (!this.disposed) this.loading = false;
		}
	}

	async selectSwarm(id: string): Promise<void> {
		if (!id) {
			this.clearSelection();
			return;
		}
		this.selectedSwarmId = id;
		this.etag = '';
		this.head = 0;
		this.messages = [];
		this.metrics = null;
		this.channelFilter = 'all';
		this.searchQuery = '';
		await this.refreshDetail({ incremental: false });
	}

	async refreshDetail(opts: { incremental?: boolean } = {}): Promise<void> {
		const id = this.selectedSwarmId;
		const repo = this.repoPath.trim();
		if (!id || !repo) return;

		const incremental = Boolean(opts.incremental && this.etag);
		if (!incremental) this.loading = true;
		this.error = null;
		try {
			const detail = await getSwarm(this.api, id, {
				repoPath: repo,
				since: incremental && this.head > 0 ? this.head : undefined,
				tail: incremental ? undefined : DEFAULT_PAGE_LIMIT,
				etag: incremental ? this.etag : undefined
			});
			if (this.disposed || this.selectedSwarmId !== id) return;
			if (detail.unchanged) return;

			this.etag = detail.etag || this.etag;
			this.head = typeof detail.head === 'number' ? detail.head : this.head;
			if (detail.roster) this.roster = detail.roster;
			if ('plan' in detail) this.plan = detail.plan ?? null;
			if (detail.member_counts) this.memberCounts = detail.member_counts;
			if (detail.active_profiles) this.activeProfiles = detail.active_profiles;
			if (detail.stalled) this.stalled = detail.stalled;
			if (Array.isArray(detail.messages)) {
				this.messages = mergeMessages(
					this.messages,
					detail.messages,
					detail.delta ? 'append' : 'replace'
				);
			}
			// Keep selected summary metadata aligned in list
			if (detail.roster) {
				const roster = detail.roster;
				this.swarms = this.swarms.map((s) =>
					s.id === roster.id
						? {
								...s,
								title: roster.title,
								status: roster.status,
								head: this.head,
								member_counts: this.memberCounts,
								active_profiles: this.activeProfiles,
								channels: roster.channels,
								updated_at: roster.updated_at
							}
						: s
				);
			}
			await this.refreshMetrics(id, repo);
		} catch (err) {
			if (this.disposed) return;
			this.error = err instanceof Error ? err.message : String(err);
		} finally {
			if (!incremental && !this.disposed) this.loading = false;
		}
	}

	private async refreshMetrics(id: string, repo: string): Promise<void> {
		try {
			const data = await getSwarmMetrics(this.api, id, repo);
			if (this.disposed || this.selectedSwarmId !== id) return;
			this.metrics = data;
		} catch {
			if (!this.disposed && this.selectedSwarmId === id) {
				this.metrics = null;
			}
		}
	}

	async loadEarlierMessages(): Promise<void> {
		const id = this.selectedSwarmId;
		const repo = this.repoPath.trim();
		if (!id || !repo || this.messages.length === 0) return;
		const earliest = this.messages[0].seq;
		if (earliest <= 1) return;

		this.loadingMore = true;
		this.error = null;
		try {
			const res = await getSwarmMessages(this.api, id, {
				repoPath: repo,
				before: earliest,
				limit: DEFAULT_PAGE_LIMIT
			});
			if (this.disposed || this.selectedSwarmId !== id) return;
			this.head = Math.max(this.head, res.head);
			this.messages = mergeMessages(this.messages, res.messages, 'prepend');
		} catch (err) {
			if (this.disposed) return;
			this.error = err instanceof Error ? err.message : String(err);
		} finally {
			if (!this.disposed) this.loadingMore = false;
		}
	}

	async createNewSwarm(input: SwarmCreateInput): Promise<boolean> {
		const repo = (input.repo_path || this.repoPath).trim();
		if (!repo) {
			this.error = 'Repository path is required';
			return false;
		}
		this.busy = true;
		this.error = null;
		try {
			const created = await createSwarm(this.api, { ...input, repo_path: repo });
			if (this.disposed) return false;
			if (repo !== this.repoPath) {
				this.repoPath = repo;
				this.persistRepoPath(repo);
			}
			const list = await listSwarms(this.api, repo);
			if (this.disposed) return false;
			this.swarms = list;
			await this.selectSwarm(created.id);
			return true;
		} catch (err) {
			if (!this.disposed) this.error = err instanceof Error ? err.message : String(err);
			return false;
		} finally {
			if (!this.disposed) this.busy = false;
		}
	}

	async completeSwarm(): Promise<boolean> {
		const id = this.selectedSwarmId;
		const repo = this.repoPath.trim();
		if (!id || !repo) return false;
		this.busy = true;
		this.error = null;
		try {
			await updateSwarm(this.api, id, repo, { status: 'completed' });
			await this.refreshDetail({ incremental: false });
			return true;
		} catch (err) {
			if (!this.disposed) this.error = err instanceof Error ? err.message : String(err);
			return false;
		} finally {
			if (!this.disposed) this.busy = false;
		}
	}

	async removeSwarm(force = false): Promise<boolean> {
		const id = this.selectedSwarmId;
		const repo = this.repoPath.trim();
		if (!id || !repo) return false;
		this.busy = true;
		this.error = null;
		try {
			await deleteSwarm(this.api, id, repo, { force });
			this.clearSelection();
			await this.loadSwarms(true);
			return true;
		} catch (err) {
			if (!this.disposed) this.error = err instanceof Error ? err.message : String(err);
			return false;
		} finally {
			if (!this.disposed) this.busy = false;
		}
	}

	async sendMessage(input: SwarmPostMessageInput): Promise<boolean> {
		const id = this.selectedSwarmId;
		const repo = this.repoPath.trim();
		if (!id || !repo || !input.text.trim()) return false;
		this.busy = true;
		this.error = null;
		try {
			const res = await postSwarmMessage(this.api, id, repo, {
				agent: input.agent?.trim() || 'coordinator',
				channel: input.channel && input.channel !== 'all' ? input.channel : 'main',
				text: input.text.trim(),
				artifacts: input.artifacts
			});
			if (this.disposed || this.selectedSwarmId !== id) return false;
			this.head = Math.max(this.head, res.seq);
			this.messages = mergeMessages(this.messages, [res.message], 'append');
			return true;
		} catch (err) {
			if (!this.disposed) this.error = err instanceof Error ? err.message : String(err);
			return false;
		} finally {
			if (!this.disposed) this.busy = false;
		}
	}

	async addChannel(name: string, topic = ''): Promise<boolean> {
		const id = this.selectedSwarmId;
		const repo = this.repoPath.trim();
		if (!id || !repo || !name.trim()) return false;
		this.busy = true;
		this.error = null;
		try {
			await createSwarmChannel(this.api, id, repo, {
				actor: 'coordinator',
				name: name.trim(),
				topic: topic.trim() || undefined
			});
			await this.refreshDetail({ incremental: false });
			return true;
		} catch (err) {
			if (!this.disposed) this.error = err instanceof Error ? err.message : String(err);
			return false;
		} finally {
			if (!this.disposed) this.busy = false;
		}
	}

	async archiveChannelByName(channel: string): Promise<boolean> {
		const id = this.selectedSwarmId;
		const repo = this.repoPath.trim();
		if (!id || !repo || !channel) return false;
		this.busy = true;
		this.error = null;
		try {
			await archiveSwarmChannel(this.api, id, channel, repo, 'coordinator');
			if (this.channelFilter === channel) this.channelFilter = 'all';
			await this.refreshDetail({ incremental: false });
			return true;
		} catch (err) {
			if (!this.disposed) this.error = err instanceof Error ? err.message : String(err);
			return false;
		} finally {
			if (!this.disposed) this.busy = false;
		}
	}

	async addMember(input: SwarmAddMemberInput): Promise<boolean> {
		const id = this.selectedSwarmId;
		const repo = this.repoPath.trim();
		if (!id || !repo) return false;
		this.busy = true;
		this.error = null;
		try {
			await addSwarmMember(this.api, id, repo, input);
			await this.refreshDetail({ incremental: false });
			return true;
		} catch (err) {
			if (!this.disposed) this.error = err instanceof Error ? err.message : String(err);
			return false;
		} finally {
			if (!this.disposed) this.busy = false;
		}
	}

	async switchMemberModel(name: string, model: string): Promise<boolean> {
		const id = this.selectedSwarmId;
		const repo = this.repoPath.trim();
		if (!id || !repo || !model.trim()) return false;
		this.busy = true;
		this.error = null;
		try {
			await updateSwarmMember(this.api, id, name, repo, {
				actor: 'coordinator',
				model: model.trim()
			});
			await this.refreshDetail({ incremental: false });
			return true;
		} catch (err) {
			if (!this.disposed) this.error = err instanceof Error ? err.message : String(err);
			return false;
		} finally {
			if (!this.disposed) this.busy = false;
		}
	}

	async killMemberByName(name: string, pruneWorktree = false): Promise<boolean> {
		const id = this.selectedSwarmId;
		const repo = this.repoPath.trim();
		if (!id || !repo) return false;
		this.busy = true;
		this.error = null;
		try {
			await killSwarmMember(this.api, id, name, repo, { pruneWorktree });
			await this.refreshDetail({ incremental: false });
			return true;
		} catch (err) {
			if (!this.disposed) this.error = err instanceof Error ? err.message : String(err);
			return false;
		} finally {
			if (!this.disposed) this.busy = false;
		}
	}

	async applyMemberWorktree(
		name: string,
		input: SwarmApplyInput = {}
	): Promise<SwarmApplyResult | null> {
		const id = this.selectedSwarmId;
		const repo = this.repoPath.trim();
		if (!id || !repo) return null;
		this.busy = true;
		this.error = null;
		try {
			const res = await applySwarmMember(this.api, id, name, repo, input);
			if (!input.dry_run) {
				await this.refreshDetail({ incremental: false });
			}
			return res;
		} catch (err) {
			if (!this.disposed) this.error = err instanceof Error ? err.message : String(err);
			return null;
		} finally {
			if (!this.disposed) this.busy = false;
		}
	}

	jumpToSeq(seq: number): void {
		if (!Number.isInteger(seq) || seq <= 0) return;
		this.activeTab = 'board';
		const target = this.messages.find((m) => m.seq === seq);
		if (target) {
			const msgChannel = target.channel || 'main';
			if (this.channelFilter !== 'all' && this.channelFilter !== msgChannel) {
				this.channelFilter = 'all';
			}
		} else {
			this.channelFilter = 'all';
		}
		if (this.searchQuery.trim()) {
			const visible = this.filteredMessages.some((m) => m.seq === seq);
			if (!visible) this.searchQuery = '';
		}
		this.highlightedSeq = seq;
		if (this.highlightTimer) clearTimeout(this.highlightTimer);
		this.highlightTimer = setTimeout(() => {
			if (this.highlightedSeq === seq) this.highlightedSeq = null;
			this.highlightTimer = null;
		}, HIGHLIGHT_MS);
	}

	handleSseEvent(event: SSEEventPayload): void {
		if (!isSwarmSseEvent(event.type)) return;
		const eventSwarmId = extractSwarmIdFromEvent(event.data);
		if (!this.selectedSwarmId) {
			if (this.repoPath.trim()) {
				void this.loadSwarms(false);
			}
			return;
		}
		if (eventSwarmId && eventSwarmId !== this.selectedSwarmId) {
			if (event.type === 'swarm_completed') {
				void this.loadSwarms(false);
			}
			return;
		}
		void this.refreshDetail({ incremental: true });
	}
}
