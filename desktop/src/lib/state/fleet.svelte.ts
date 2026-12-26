import { getContext, setContext } from 'svelte';
import { SvelteMap, SvelteSet } from 'svelte/reactivity';
import { toast } from 'svelte-sonner';
import { ApiClient } from '$lib/api/client';
import { defaultDevLogReporter, formatErrorReason, installErrorBridge } from '$lib/dev-logs';
import {
	getDaemonConfig,
	openExternalUrl,
	openPopoutHubWindow,
	openPopoutWindow,
	pickFolder,
	sendAttentionNotification
} from '$lib/api/runtime';
import { subscribeEventStream } from '$lib/api/sse';
import {
	applySSEPayload,
	averagePoolQuota,
	buildAwaySummary,
	buildQuotaMap,
	countByAttention,
	groupSessionsByProject,
	pickBestHealthyProfile,
	rankFailoverCandidates,
	resolveSessionAttention,
	rollupAttention,
	totalHubRamMb,
	totalSessionRamMb
} from '$lib/state/fleet';
import type {
	AgentSession,
	AttentionState,
	AuthProfileStatus,
	AwaySummary,
	DaemonConfig,
	DeckLayout,
	FailoverMode,
	HubInstance,
	ProfileInfo,
	ProfileStat,
	ProfileStatsReport,
	QuotaHistoryFleetResponse,
	QuotaHistorySeries,
	QuotaServerPayload,
	RouteCandidate,
	SSEEventPayload,
	StageKind,
	StageMode,
	WorktreeInfo
} from '$lib/types';

const DEFAULT_DECK: DeckLayout = {
	id: 'default',
	name: 'Principal',
	mode: 'dashboard',
	session_ids: [],
	projects: []
};

const AWAY_THRESHOLD_MS = 5 * 60 * 1000;

export class FleetState {
	api = new ApiClient('http://127.0.0.1:8989');

	daemon = $state<DaemonConfig>({
		base_url: 'http://127.0.0.1:8989',
		token: '',
		managed: false,
		binary_found: true,
		error: null
	});
	connected = $state(false);
	loading = $state(true);
	refreshingQuota = $state(false);

	profiles = $state.raw<ProfileInfo[]>([]);
	authStatuses = $state.raw<AuthProfileStatus[]>([]);
	quotas = $state.raw<QuotaServerPayload[]>([]);
	quotaHistory = $state.raw<QuotaHistoryFleetResponse | null>(null);
	statsReport = $state.raw<ProfileStatsReport | null>(null);
	sessions = $state.raw<AgentSession[]>([]);
	hubs = $state.raw<HubInstance[]>([]);
	hubLoading = $state<Record<string, boolean>>({});
	worktrees = $state.raw<WorktreeInfo[]>([]);
	decks = $state.raw<DeckLayout[]>([DEFAULT_DECK]);
	activeDeckId = $state('default');
	extraProjects = $state<string[]>([]);

	stageMode = $state<StageMode>('dashboard');
	stageKind = $state<StageKind>('hub');
	activeHubProfile = $state<string | null>(null);
	selectedSessionId = $state<string | null>(null);
	selectedProfileName = $state<string | null>(null);
	sidebarOpen = $state(true);
	sidecarOpen = $state(false);
	logsOpen = $state(false);
	toolbeltOpen = $state(false);
	swarmOpen = $state(false);
	inspectorOpen = $state(true);
	ecoMode = $state(false);

	failoverSessionId = $state<string | null>(null);
	failoverHubProfile = $state<string | null>(null);
	failoverHubCwd = $state<string | undefined>(undefined);
	failoverCandidates = $state.raw<RouteCandidate[]>([]);
	goToOpen = $state(false);
	newProfileOpen = $state(false);
	newSessionOpen = $state(false);
	newSessionDefaultCwd = $state('');
	awaySummary = $state<AwaySummary | null>(null);

	toolbeltVersion = $state(0);

	private stopSse: (() => void) | null = null;
	private stopErrorBridge: (() => void) | null = null;
	private lastActiveAt = Date.now();
	private notifiedStates = new SvelteMap<string, AttentionState>();
	private swarmListeners = new SvelteSet<(event: SSEEventPayload) => void>();

	quotaMap = $derived(buildQuotaMap(this.quotas));

	statsMap = $derived.by(() => {
		const map = new SvelteMap<string, ProfileStat>();
		for (const item of this.statsReport?.profiles ?? []) {
			map.set(item.name, item);
		}
		return map;
	});

	historyMap = $derived.by(() => {
		const map = new SvelteMap<string, QuotaHistorySeries>();
		for (const item of this.quotaHistory?.profiles ?? []) {
			map.set(item.profile, item);
		}
		return map;
	});

	authMap = $derived.by(() => {
		const map = new SvelteMap<string, AuthProfileStatus>();
		for (const item of this.authStatuses) {
			map.set(item.profile, item);
		}
		return map;
	});

	activeDeck = $derived(
		this.decks.find((d) => d.id === this.activeDeckId) ?? this.decks[0] ?? DEFAULT_DECK
	);

	hubMap = $derived.by(() => {
		const map = new SvelteMap<string, HubInstance>();
		for (const hub of this.hubs) {
			map.set(hub.profile, hub);
		}
		return map;
	});

	activeHub = $derived(
		this.hubs.find((h) => h.profile === this.activeHubProfile) ?? this.hubs[0] ?? null
	);

	activeSessions = $derived(this.sessions.filter((s) => s.status === 'running'));

	selectedSession = $derived(
		this.sessions.find((s) => s.id === this.selectedSessionId) ??
			this.activeSessions[0] ??
			this.sessions[0] ??
			null
	);

	selectedProfile = $derived(
		this.profiles.find(
			(p) =>
				p.name ===
				(this.selectedProfileName ??
					(this.stageKind === 'hub' ? this.activeHub?.profile : this.selectedSession?.profile))
		) ??
			this.profiles[0] ??
			null
	);

	attentionCounts = $derived(countByAttention(this.sessions, this.quotaMap));

	globalAttention = $derived(
		rollupAttention(this.sessions.map((s) => resolveSessionAttention(s, this.quotaMap)))
	);

	poolQuotaAvg = $derived(averagePoolQuota(this.quotaMap.values()));

	totalRamMb = $derived(totalSessionRamMb(this.activeSessions) + totalHubRamMb(this.hubs));

	projectGroups = $derived(
		groupSessionsByProject(this.sessions, this.worktrees, this.extraProjects, this.quotaMap)
	);

	activeProfileCount = $derived(this.profiles.filter((p) => p.is_running).length);

	bestCandidate = (exclude?: string) =>
		rankFailoverCandidates(this.profiles, this.quotaMap, exclude)[0] ?? null;

	async init(): Promise<void> {
		this.loading = true;
		try {
			const savedEco = globalThis.localStorage?.getItem('mg-desktop-eco');
			if (savedEco === '1') this.ecoMode = true;
			const savedProjects = globalThis.localStorage?.getItem('mg-desktop-projects');
			if (savedProjects) {
				const parsed = JSON.parse(savedProjects);
				if (Array.isArray(parsed)) this.extraProjects = parsed;
			}
		} catch {
			// Ignore storage failures
		}

		this.daemon = await getDaemonConfig();
		this.api.configure(this.daemon.base_url, this.daemon.token);
		defaultDevLogReporter.configure(this.daemon.base_url, this.daemon.token);
		defaultDevLogReporter.setEnabled(true);
		this.stopErrorBridge?.();
		this.stopErrorBridge = installErrorBridge(defaultDevLogReporter);
		if (this.daemon.error) {
			this.notifyError('daemon', 'Daemon indisponível', this.daemon.error);
		}

		await this.refreshAll();
		this.connectSse();
		this.loading = false;
	}

	destroy(): void {
		this.stopSse?.();
		this.stopSse = null;
		this.stopErrorBridge?.();
		this.stopErrorBridge = null;
		this.swarmListeners.clear();
	}

	onSwarmEvent(listener: (event: SSEEventPayload) => void): () => void {
		this.swarmListeners.add(listener);
		return () => {
			this.swarmListeners.delete(listener);
		};
	}

	private connectSse(): void {
		this.stopSse?.();
		this.stopSse = subscribeEventStream(this.api.eventsUrl(), {
			onStatus: (ok) => {
				this.connected = ok;
			},
			onEvent: (evt) => {
				if (evt.type === 'ping') return;
				const patch = applySSEPayload(evt.type, evt.data, {
					profiles: this.profiles,
					quotas: this.quotas,
					sessions: this.sessions,
					hubs: this.hubs
				});
				if (patch.profiles) this.profiles = patch.profiles;
				if (patch.quotas) this.quotas = patch.quotas;
				if (patch.sessions) {
					this.sessions = patch.sessions;
					this.notifyCriticalChanges(patch.sessions);
				}
				if (patch.hubs) {
					this.hubs = patch.hubs;
					if (
						!this.activeHubProfile ||
						!patch.hubs.some((h) => h.profile === this.activeHubProfile)
					) {
						this.activeHubProfile = patch.hubs[0]?.profile ?? null;
					}
				}
				if (evt.type === 'auth') {
					void this.api
						.getAuthStatus()
						.then((list) => (this.authStatuses = list))
						.catch(() => {});
				}
				if (evt.type === 'action' && evt.data && typeof evt.data === 'object') {
					const action = (evt.data as { action?: unknown }).action;
					if (action === 'toolbelt' || action === 'sharing') {
						this.toolbeltVersion += 1;
					}
				}
				if (evt.type.startsWith('swarm_')) {
					for (const listener of this.swarmListeners) {
						listener(evt);
					}
				}
			}
		});
	}

	private notifyCriticalChanges(sessions: AgentSession[]): void {
		for (const s of sessions) {
			const st = resolveSessionAttention(s, this.quotaMap);
			const prev = this.notifiedStates.get(s.id);
			if (st !== prev && (st === 'blocked' || st === 'quota_exhausted')) {
				const title =
					st === 'blocked' ? `Sessão aguardando (${s.profile})` : `Cota esgotada (${s.profile})`;
				const body = s.label || s.cwd || s.id;
				void sendAttentionNotification(title, body);
			}
			this.notifiedStates.set(s.id, st);
		}
	}

	async refreshAll(): Promise<void> {
		const [
			profilesRes,
			authRes,
			quotaRes,
			sessionsRes,
			hubsRes,
			worktreesRes,
			decksRes,
			historyRes,
			statsRes
		] = await Promise.allSettled([
			this.api.listProfiles(),
			this.api.getAuthStatus(),
			this.api.getQuota(),
			this.api.listSessions(),
			this.api.listHubs(),
			this.api.listWorktrees(),
			this.api.listDecks(),
			this.api.getQuotaHistory(),
			this.api.getStats()
		]);

		if (profilesRes.status === 'fulfilled') this.profiles = profilesRes.value;
		if (authRes.status === 'fulfilled') this.authStatuses = authRes.value;
		if (quotaRes.status === 'fulfilled') this.quotas = quotaRes.value;
		if (historyRes.status === 'fulfilled') this.quotaHistory = historyRes.value;
		if (statsRes.status === 'fulfilled') this.statsReport = statsRes.value;
		if (sessionsRes.status === 'fulfilled') {
			this.sessions = sessionsRes.value;
			if (!this.selectedSessionId && sessionsRes.value.length > 0) {
				this.selectedSessionId = sessionsRes.value[0].id;
			}
		}
		if (hubsRes.status === 'fulfilled') {
			this.hubs = hubsRes.value;
			if (!this.activeHubProfile && hubsRes.value.length > 0) {
				this.activeHubProfile = hubsRes.value[0].profile;
			}
		}
		if (worktreesRes.status === 'fulfilled') this.worktrees = worktreesRes.value;
		if (decksRes.status === 'fulfilled' && decksRes.value.length > 0) {
			this.decks = decksRes.value;
		}
	}

	async refreshQuota(): Promise<void> {
		this.refreshingQuota = true;
		try {
			const refreshed = await this.api.refreshQuota();
			if (refreshed.length > 0) this.quotas = refreshed;
			else this.quotas = await this.api.getQuota();
			void this.api
				.getQuotaHistory()
				.then((h) => (this.quotaHistory = h))
				.catch(() => {});
			toast.success('Cotas atualizadas');
		} catch (err) {
			this.notifyError('fleet:refreshQuota', 'Falha ao atualizar cotas', err);
		} finally {
			this.refreshingQuota = false;
		}
	}

	setEcoMode(enabled: boolean): void {
		this.ecoMode = enabled;
		try {
			globalThis.localStorage?.setItem('mg-desktop-eco', enabled ? '1' : '0');
		} catch {
			// Ignore storage failures
		}
	}

	setStageMode(mode: StageMode): void {
		this.swarmOpen = false;
		this.stageMode = mode;
	}

	setStageKind(kind: StageKind): void {
		this.stageKind = kind;
	}

	selectHub(profile: string, focus = false): void {
		this.swarmOpen = false;
		this.activeHubProfile = profile;
		this.selectedProfileName = profile;
		this.stageKind = 'hub';
		if (focus) this.stageMode = 'focus';
	}

	stepHub(delta: number): void {
		const list = this.hubs;
		if (list.length === 0) return;
		const idx = list.findIndex((h) => h.profile === this.activeHub?.profile);
		const nextIdx = idx < 0 ? 0 : (idx + delta + list.length) % list.length;
		this.selectHub(list[nextIdx].profile);
	}

	selectSession(id: string, focus = false): void {
		this.swarmOpen = false;
		this.selectedSessionId = id;
		this.stageKind = 'terminal';
		const session = this.sessions.find((s) => s.id === id);
		if (session) this.selectedProfileName = session.profile;
		if (focus) this.stageMode = 'focus';
		void this.api.markSessionSeen(id).catch(() => {});
	}

	stepSession(delta: number): void {
		const list = this.sessions;
		if (list.length === 0) return;
		const idx = list.findIndex((s) => s.id === this.selectedSessionId);
		const nextIdx = idx < 0 ? 0 : (idx + delta + list.length) % list.length;
		this.selectSession(list[nextIdx].id);
	}

	async addProjectFolder(): Promise<void> {
		const picked = await pickFolder();
		if (!picked) return;
		if (!this.extraProjects.includes(picked)) {
			this.extraProjects = [...this.extraProjects, picked];
			try {
				globalThis.localStorage?.setItem('mg-desktop-projects', JSON.stringify(this.extraProjects));
			} catch {
				// Ignore storage errors
			}
		}
		this.newSessionDefaultCwd = picked;
		this.newSessionOpen = true;
	}

	openNewSession(cwd = ''): void {
		this.newSessionDefaultCwd = cwd;
		this.newSessionOpen = true;
	}

	async createSession(input: {
		profile: string;
		cwd: string;
		label?: string;
		args?: string[];
	}): Promise<void> {
		const profile = input.profile || pickBestHealthyProfile(this.profiles, this.quotaMap);
		try {
			const created = await this.api.createSession({
				profile,
				cwd: input.cwd || undefined,
				label: input.label || undefined,
				args: input.args?.length ? input.args : undefined
			});
			this.sessions = [created, ...this.sessions.filter((s) => s.id !== created.id)];
			this.selectedSessionId = created.id;
			this.selectedProfileName = created.profile;
			this.stageKind = 'terminal';
			if (this.stageMode === 'dashboard') this.stageMode = 'grid';
			this.newSessionOpen = false;
			toast.success(`Sessão agy iniciada (${created.profile})`);
		} catch (err) {
			this.notifyError('fleet:createSession', 'Erro ao iniciar sessão', err);
		}
	}

	async closeSession(id: string): Promise<void> {
		try {
			await this.api.deleteSession(id);
			this.sessions = this.sessions.filter((s) => s.id !== id);
			if (this.selectedSessionId === id) {
				this.selectedSessionId = this.sessions[0]?.id ?? null;
			}
			toast.success('Sessão encerrada');
		} catch (err) {
			this.notifyError('fleet:closeSession', 'Erro ao encerrar sessão', err, { session_id: id });
		}
	}

	async restartSession(session: AgentSession): Promise<void> {
		await this.closeSession(session.id);
		await this.createSession({
			profile: session.profile,
			cwd: session.cwd,
			label: session.label,
			args: session.args
		});
	}

	async openFailover(sessionId: string): Promise<void> {
		this.failoverHubProfile = null;
		this.failoverHubCwd = undefined;
		this.failoverSessionId = sessionId;
		const session = this.sessions.find((s) => s.id === sessionId);
		const local = rankFailoverCandidates(this.profiles, this.quotaMap, session?.profile);
		this.failoverCandidates = local;
		try {
			const remote = await this.api.getRouteCandidates('', session ? [session.profile] : []);
			if (remote.length > 0) this.failoverCandidates = remote;
		} catch {
			// Keep locally computed candidate ranking when backend route endpoint is offline
		}
	}

	async openHubFailover(profile: string, cwd?: string): Promise<void> {
		this.failoverSessionId = null;
		this.failoverHubProfile = profile;
		this.failoverHubCwd = cwd;
		const local = rankFailoverCandidates(this.profiles, this.quotaMap, profile);
		this.failoverCandidates = local;
		try {
			const remote = await this.api.getRouteCandidates('', [profile]);
			if (remote.length > 0) this.failoverCandidates = remote;
		} catch {
			// Keep locally computed candidate ranking when backend route endpoint is offline
		}
	}

	async executeFailover(
		sessionId: string,
		targetProfile: string,
		mode: FailoverMode,
		note: string
	): Promise<void> {
		try {
			const updated = await this.api.handoffSession(sessionId, {
				target_profile: targetProfile,
				mode,
				note: note.trim() || undefined
			});
			this.sessions = [
				updated,
				...this.sessions.filter((s) => s.id !== sessionId && s.id !== updated.id)
			];
			this.selectedSessionId = updated.id;
			this.selectedProfileName = updated.profile;
			this.failoverSessionId = null;
			toast.success(`Sessão transferida para ${targetProfile}`);
		} catch (err) {
			this.notifyError('fleet:failover', 'Falha na troca de conta', err, {
				target_profile: targetProfile
			});
		}
	}

	async createProfile(name: string, authOnly: boolean, loginNow: boolean): Promise<void> {
		try {
			const profile = await this.api.createProfile({ name, auth_only: authOnly });
			this.profiles = [...this.profiles.filter((p) => p.name !== profile.name), profile];
			this.newProfileOpen = false;
			toast.success(`Perfil "${profile.name}" criado`);
			if (loginNow) await this.startLogin(profile.name);
		} catch (err) {
			this.notifyError('fleet:createProfile', 'Falha ao criar perfil', err, { profile: name });
		}
	}

	async startLogin(profile: string): Promise<void> {
		try {
			const res = await this.api.startAuthLogin(profile);
			const url = res.auth_url || res.url;
			if (url) {
				await openExternalUrl(url);
				toast.info(`Autenticação aberta para ${profile}`);
			} else {
				toast.success(`Fluxo OAuth iniciado para ${profile}`);
			}
		} catch (err) {
			this.notifyError('fleet:startLogin', 'Falha ao iniciar login OAuth', err, { profile });
		}
	}

	async launchIde(profile: string): Promise<void> {
		try {
			await this.api.launchProfile(profile);
			toast.success(`Antigravity IDE aberto (${profile})`);
		} catch (err) {
			this.notifyError('fleet:launchIde', 'Erro ao abrir IDE', err, { profile });
		}
	}

	async openAntigravityGui(
		profile: string,
		cwd?: string,
		focusMode = false
	): Promise<HubInstance | null> {
		const target = profile || pickBestHealthyProfile(this.profiles, this.quotaMap);
		if (!target) {
			this.notifyError(
				'fleet:openAntigravityGui',
				'Nenhuma conta disponível',
				'Crie e autentique uma conta primeiro.'
			);
			return null;
		}
		const existing = this.hubs.find((h) => h.profile === target);
		if (existing && !cwd) {
			this.activeHubProfile = existing.profile;
			this.selectedProfileName = existing.profile;
			this.stageKind = 'hub';
			if (this.stageMode === 'dashboard' || focusMode) {
				this.stageMode = focusMode || this.hubs.length <= 1 ? 'focus' : 'grid';
			}
			return existing;
		}

		this.hubLoading = { ...this.hubLoading, [target]: true };
		try {
			const hub = await this.api.openProfileHub(target, cwd);
			const nextHubs = [hub, ...this.hubs.filter((h) => h.profile !== hub.profile)];
			this.hubs = nextHubs;
			this.activeHubProfile = hub.profile;
			this.selectedProfileName = hub.profile;
			this.stageKind = 'hub';
			if (this.stageMode === 'dashboard' || focusMode) {
				this.stageMode = focusMode || nextHubs.length <= 1 ? 'focus' : 'grid';
			}
			toast.success(`Antigravity aberto na tela (${hub.profile})`);
			return hub;
		} catch (err) {
			this.notifyError('fleet:openAntigravityGui', 'Erro ao abrir Antigravity', err, {
				profile: target
			});
			return null;
		} finally {
			const nextLoading = { ...this.hubLoading };
			delete nextLoading[target];
			this.hubLoading = nextLoading;
		}
	}

	async closeAntigravityGui(profile: string): Promise<void> {
		try {
			await this.api.stopProfileHub(profile);
			const remaining = this.hubs.filter((h) => h.profile !== profile);
			this.hubs = remaining;
			if (this.activeHubProfile === profile) {
				this.activeHubProfile = remaining[0]?.profile ?? null;
			}
			if (remaining.length === 0 && this.sessions.length > 0 && this.stageMode !== 'dashboard') {
				this.stageKind = 'terminal';
			}
			toast.success(`Instância Antigravity fechada (${profile})`);
		} catch (err) {
			this.notifyError('fleet:closeAntigravityGui', 'Erro ao fechar Antigravity', err, { profile });
		}
	}

	async switchHubAccount(
		fromProfile: string,
		toProfile: string,
		cwd?: string,
		closeSource = false
	): Promise<void> {
		if (!toProfile) return;
		const opened = await this.openAntigravityGui(toProfile, cwd, this.stageMode === 'focus');
		if (!opened) return;
		if (closeSource && fromProfile && fromProfile !== toProfile) {
			await this.closeAntigravityGui(fromProfile);
		}
		this.failoverHubProfile = null;
		this.failoverHubCwd = undefined;
		toast.success(`Antigravity alternado para ${toProfile}`);
	}

	async openHub(profile: string): Promise<void> {
		await this.openAntigravityGui(profile);
	}

	async popoutHub(hub: HubInstance): Promise<void> {
		const ok = await openPopoutHubWindow(hub.profile, `Antigravity — ${hub.profile}`);
		if (!ok) {
			this.notifyError(
				'fleet:popoutHub',
				'Não foi possível destacar janela do Antigravity',
				undefined,
				{ profile: hub.profile }
			);
		}
	}

	async popoutSession(session: AgentSession): Promise<void> {
		const ok = await openPopoutWindow(
			session.id,
			`${session.profile} — ${session.label || session.cwd}`
		);
		if (!ok) {
			this.notifyError(
				'fleet:popoutSession',
				'Não foi possível abrir janela destacada',
				undefined,
				{ session_id: session.id, profile: session.profile }
			);
		}
	}

	private notifyError(
		target: string,
		title: string,
		err?: unknown,
		extraFields?: Record<string, string>
	): void {
		const formatted = err !== undefined ? formatErrorReason(err) : undefined;
		const fields: Record<string, string> = { ...formatted?.fields, ...extraFields };
		const msg = formatted?.message ? `${title}: ${formatted.message}` : title;
		defaultDevLogReporter.report(
			'error',
			target,
			msg,
			Object.keys(fields).length > 0 ? fields : undefined,
			formatted?.traceId
		);
		if (err !== undefined) {
			toast.error(title, { description: String(err) });
		} else {
			toast.error(title);
		}
	}

	handleVisibilityChange(hidden: boolean): void {
		if (hidden) {
			this.lastActiveAt = Date.now();
			return;
		}
		const awayMs = Date.now() - this.lastActiveAt;
		if (awayMs >= AWAY_THRESHOLD_MS) {
			const summary = buildAwaySummary(this.sessions, this.quotaMap, Math.round(awayMs / 60000));
			if (summary.items.length > 0) this.awaySummary = summary;
		}
		this.lastActiveAt = Date.now();
	}

	updateSessionLocal(updated: AgentSession): void {
		this.sessions = this.sessions.map((s) => (s.id === updated.id ? updated : s));
	}
}

const FLEET_KEY = Symbol('multigravity-fleet');

export function setFleet(instance = new FleetState()): FleetState {
	setContext(FLEET_KEY, instance);
	return instance;
}

export function getFleet(): FleetState {
	return getContext<FleetState>(FLEET_KEY);
}

export { FLEET_KEY };
