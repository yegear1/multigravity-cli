import { normalizeHub, normalizeQuotaPayloads, normalizeSession } from '$lib/state/fleet';
import type {
	AgentSession,
	AuthProfileStatus,
	CreateProfileInput,
	CreateSessionInput,
	DeckLayout,
	DevLogQuery,
	DevLogQueryResponse,
	HandoffInput,
	HubInstance,
	ProfileInfo,
	ProfileStatsReport,
	ProfileToolbelt,
	QuotaHistoryFleetResponse,
	QuotaServerPayload,
	RouteCandidate,
	ToolbeltItemKind,
	WorktreeInfo,
	WorktreeStatus
} from '$lib/types';

export class ApiError extends Error {
	status: number;
	traceId?: string;
	constructor(message: string, status: number, traceId?: string) {
		super(message);
		this.name = 'ApiError';
		this.status = status;
		this.traceId = traceId;
	}
}

interface Envelope<T> {
	success?: boolean;
	data?: T;
	error?: string;
}

function unwrap<T>(payload: unknown): T {
	if (payload && typeof payload === 'object' && 'success' in payload) {
		const env = payload as Envelope<T>;
		if (env.success === false) {
			throw new ApiError(env.error || 'Request failed', 400);
		}
		return env.data as T;
	}
	return payload as T;
}

export class ApiClient {
	baseUrl: string;
	token: string;

	constructor(baseUrl: string, token = '') {
		this.baseUrl = baseUrl.replace(/\/+$/, '');
		this.token = token;
	}

	configure(baseUrl: string, token = ''): void {
		this.baseUrl = baseUrl.replace(/\/+$/, '');
		this.token = token;
	}

	private headers(extra?: Record<string, string>): Record<string, string> {
		const h: Record<string, string> = { Accept: 'application/json', ...extra };
		if (this.token) h.Authorization = `Bearer ${this.token}`;
		return h;
	}

	private async request<T>(path: string, init?: RequestInit): Promise<T> {
		const hasBody = init?.body !== undefined;
		const res = await fetch(`${this.baseUrl}${path}`, {
			...init,
			headers: this.headers(hasBody ? { 'Content-Type': 'application/json' } : undefined)
		});
		const text = await res.text();
		let parsed: unknown = null;
		if (text) {
			try {
				parsed = JSON.parse(text);
			} catch {
				parsed = text;
			}
		}
		if (!res.ok) {
			const msg =
				parsed && typeof parsed === 'object' && 'error' in parsed
					? String((parsed as { error: unknown }).error)
					: res.statusText || `HTTP ${res.status}`;
			const traceId = res.headers.get('X-Request-ID') ?? undefined;
			throw new ApiError(msg, res.status, traceId);
		}
		return unwrap<T>(parsed);
	}

	async health(): Promise<{ status?: string; ok?: boolean }> {
		return this.request('/health');
	}

	async listProfiles(): Promise<ProfileInfo[]> {
		const data = await this.request<ProfileInfo[] | null>('/api/v1/profiles');
		return Array.isArray(data) ? data : [];
	}

	async createProfile(input: CreateProfileInput): Promise<ProfileInfo> {
		return this.request('/api/v1/profiles', {
			method: 'POST',
			body: JSON.stringify(input)
		});
	}

	async launchProfile(name: string, args?: string[]): Promise<unknown> {
		return this.request(`/api/v1/profiles/${encodeURIComponent(name)}/launch`, {
			method: 'POST',
			body: JSON.stringify({ args: args ?? [] })
		});
	}

	async setProfileColor(name: string, color: string): Promise<unknown> {
		return this.request(`/api/v1/profiles/${encodeURIComponent(name)}/color`, {
			method: 'POST',
			body: JSON.stringify({ color })
		});
	}

	async listHubs(): Promise<HubInstance[]> {
		const data = await this.request<unknown[] | null>('/api/v1/hubs');
		return Array.isArray(data) ? data.map((item) => normalizeHub(item)) : [];
	}

	async openProfileHub(name: string, cwd?: string): Promise<HubInstance> {
		const data = await this.request<unknown>(`/api/v1/profiles/${encodeURIComponent(name)}/hub`, {
			method: 'POST',
			body: JSON.stringify(cwd ? { cwd } : {})
		});
		return normalizeHub(data);
	}

	async stopProfileHub(name: string): Promise<{ profile: string; stopped: boolean }> {
		return this.request<{ profile: string; stopped: boolean }>(
			`/api/v1/profiles/${encodeURIComponent(name)}/hub`,
			{
				method: 'DELETE'
			}
		);
	}

	async getAuthStatus(): Promise<AuthProfileStatus[]> {
		const data = await this.request<AuthProfileStatus[] | Record<string, AuthProfileStatus> | null>(
			'/api/v1/auth/status'
		);
		if (Array.isArray(data)) return data;
		if (data && typeof data === 'object') return Object.values(data);
		return [];
	}

	async startAuthLogin(profile: string): Promise<{ auth_url?: string; url?: string }> {
		return this.request(`/api/v1/auth/${encodeURIComponent(profile)}/login`, {
			method: 'POST'
		});
	}

	async logoutAuth(profile: string): Promise<unknown> {
		return this.request(`/api/v1/auth/${encodeURIComponent(profile)}/logout`, {
			method: 'POST'
		});
	}

	async getQuota(): Promise<QuotaServerPayload[]> {
		const data = await this.request<unknown>('/api/v1/quota');
		return normalizeQuotaPayloads(data);
	}

	async refreshQuota(): Promise<QuotaServerPayload[]> {
		const data = await this.request<unknown>('/api/v1/quota/refresh', {
			method: 'POST'
		});
		return normalizeQuotaPayloads(data);
	}

	async getQuotaHistory(
		query: { since?: string; until?: string; source?: string; limit?: number } = {}
	): Promise<QuotaHistoryFleetResponse> {
		const params = new URLSearchParams();
		if (query.since) params.set('since', query.since);
		if (query.until) params.set('until', query.until);
		if (query.source) params.set('source', query.source);
		if (query.limit && query.limit > 0) params.set('limit', String(query.limit));
		const qs = params.toString();
		const data = await this.request<QuotaHistoryFleetResponse | null>(
			`/api/v1/quota/history${qs ? `?${qs}` : ''}`
		);
		return {
			profiles: Array.isArray(data?.profiles) ? data.profiles : [],
			summary: data?.summary ?? {
				samples: 0,
				prompt_tokens: 0,
				completion_tokens: 0,
				total_tokens: 0
			}
		};
	}

	async getStats(): Promise<ProfileStatsReport> {
		const data = await this.request<ProfileStatsReport | null>('/api/v1/stats');
		return {
			profiles: Array.isArray(data?.profiles) ? data.profiles : [],
			total_size: typeof data?.total_size === 'string' ? data.total_size : ''
		};
	}

	async getRouteCandidates(model = '', exclude: string[] = []): Promise<RouteCandidate[]> {
		const params = new URLSearchParams();
		if (model) params.set('model', model);
		if (exclude.length > 0) params.set('exclude', exclude.join(','));
		const q = params.toString();
		const data = await this.request<Array<Record<string, unknown>> | null>(
			`/api/v1/route/candidates${q ? `?${q}` : ''}`
		);
		if (!Array.isArray(data)) return [];
		return data.map((c) => {
			const pct = (pctKey: string, fracKey: string): number | null => {
				if (typeof c[pctKey] === 'number') return c[pctKey] as number;
				if (typeof c[fracKey] === 'number' && c.quota_known !== false) {
					return Math.round(Math.max(0, Math.min(100, (c[fracKey] as number) * 100)));
				}
				return null;
			};
			const rem = pct('remaining_pct', 'routing_fraction') ?? 0;
			const healthy =
				typeof c.healthy === 'boolean'
					? c.healthy
					: Boolean(c.authenticated !== false && !c.in_cooldown && rem > 5);
			return {
				profile: String(c.profile ?? ''),
				email: typeof c.email === 'string' ? c.email : undefined,
				score: typeof c.score === 'number' ? c.score : rem,
				remaining_pct: rem,
				five_hour_pct: pct('five_hour_pct', 'five_hour_fraction'),
				weekly_pct: pct('weekly_pct', 'weekly_fraction'),
				healthy,
				reason: typeof c.reason === 'string' ? c.reason : undefined
			};
		});
	}

	async listSessions(): Promise<AgentSession[]> {
		const data = await this.request<unknown[] | null>('/api/v1/agent/sessions');
		return Array.isArray(data) ? data.map((item) => normalizeSession(item)) : [];
	}

	async createSession(input: CreateSessionInput): Promise<AgentSession> {
		const data = await this.request<unknown>('/api/v1/agent/sessions', {
			method: 'POST',
			body: JSON.stringify({
				command: input.command || 'agy',
				agent_type: input.agent_type || 'agy',
				...input
			})
		});
		return normalizeSession(data);
	}

	async deleteSession(id: string): Promise<unknown> {
		return this.request(`/api/v1/agent/sessions/${encodeURIComponent(id)}`, {
			method: 'DELETE'
		});
	}

	async markSessionSeen(id: string): Promise<unknown> {
		return this.request(`/api/v1/agent/sessions/${encodeURIComponent(id)}/seen`, {
			method: 'POST'
		});
	}

	async handoffSession(id: string, input: HandoffInput): Promise<AgentSession> {
		const wireMode = input.mode === 'warm_db' ? 'trajectory' : 'context';
		const data = await this.request<Record<string, unknown>>(
			`/api/v1/agent/sessions/${encodeURIComponent(id)}/handoff`,
			{
				method: 'POST',
				body: JSON.stringify({
					target_profile: input.target_profile,
					mode: wireMode,
					stop_source: true,
					extra_note: input.note
				})
			}
		);
		if (data && typeof data === 'object' && 'new_session' in data && data.new_session) {
			return normalizeSession(data.new_session);
		}
		return normalizeSession(data);
	}

	async sendSessionInput(id: string, data: string): Promise<unknown> {
		return this.request(`/api/v1/agent/sessions/${encodeURIComponent(id)}/input`, {
			method: 'POST',
			body: JSON.stringify({ data })
		});
	}

	async resizeSession(id: string, rows: number, cols: number): Promise<unknown> {
		return this.request(`/api/v1/agent/sessions/${encodeURIComponent(id)}/resize`, {
			method: 'POST',
			body: JSON.stringify({ rows, cols })
		});
	}

	async listDecks(): Promise<DeckLayout[]> {
		const data = await this.request<Array<Record<string, unknown>> | null>('/api/v1/decks');
		if (!Array.isArray(data)) return [];
		return data.map((d) => ({
			id: String(d.id ?? 'default'),
			name: String(d.name ?? 'Principal'),
			mode: (d.mode ?? d.layout ?? 'dashboard') as DeckLayout['mode'],
			session_ids: Array.isArray(d.session_ids) ? (d.session_ids as string[]) : [],
			primary_session_id:
				typeof d.primary_session_id === 'string' ? d.primary_session_id : undefined,
			projects: Array.isArray(d.projects) ? (d.projects as string[]) : [],
			updated_at: typeof d.updated_at === 'string' ? d.updated_at : undefined
		}));
	}

	async saveDeck(deck: DeckLayout): Promise<DeckLayout> {
		const data = await this.request<Record<string, unknown>>(
			`/api/v1/decks/${encodeURIComponent(deck.id)}`,
			{
				method: 'PUT',
				body: JSON.stringify({ ...deck, layout: deck.mode })
			}
		);
		return {
			...deck,
			mode: (data.mode ?? data.layout ?? deck.mode) as DeckLayout['mode'],
			updated_at: typeof data.updated_at === 'string' ? data.updated_at : deck.updated_at
		};
	}

	async deleteDeck(id: string): Promise<unknown> {
		return this.request(`/api/v1/decks/${encodeURIComponent(id)}`, {
			method: 'DELETE'
		});
	}

	async listWorktrees(): Promise<WorktreeInfo[]> {
		const data = await this.request<WorktreeInfo[] | null>('/api/v1/worktrees');
		return Array.isArray(data) ? data : [];
	}

	async createWorktree(input: {
		id: string;
		repo_path: string;
		branch?: string;
		profile?: string;
	}): Promise<WorktreeInfo> {
		return this.request('/api/v1/worktrees', {
			method: 'POST',
			body: JSON.stringify(input)
		});
	}

	async getWorktreeStatus(id: string): Promise<WorktreeStatus> {
		return this.request(`/api/v1/worktrees/${encodeURIComponent(id)}/status`);
	}

	async getWorktreeDiff(id: string): Promise<string> {
		const data = await this.request<string | { diff?: string }>(
			`/api/v1/worktrees/${encodeURIComponent(id)}/diff`
		);
		if (typeof data === 'string') return data;
		return data?.diff ?? '';
	}

	eventsUrl(): string {
		const qs = this.token ? `?token=${encodeURIComponent(this.token)}` : '';
		return `${this.baseUrl}/api/v1/events${qs}`;
	}

	sessionWsUrl(id: string): string {
		const wsBase = this.baseUrl.replace(/^http/i, 'ws');
		const qs = this.token ? `?token=${encodeURIComponent(this.token)}` : '';
		return `${wsBase}/api/v1/agent/sessions/${encodeURIComponent(id)}/ws${qs}`;
	}

	sessionStreamUrl(id: string): string {
		const qs = this.token ? `?token=${encodeURIComponent(this.token)}` : '';
		return `${this.baseUrl}/api/v1/agent/sessions/${encodeURIComponent(id)}/stream${qs}`;
	}

	async getDevLogs(query: DevLogQuery = {}): Promise<DevLogQueryResponse> {
		const params = new URLSearchParams();
		if (query.level) params.set('level', query.level);
		if (query.source) params.set('source', query.source);
		if (query.trace_id) params.set('trace_id', query.trace_id);
		if (query.since_id && query.since_id > 0) params.set('since_id', String(query.since_id));
		if (query.limit && query.limit > 0) params.set('limit', String(query.limit));
		if (query.include_crash) params.set('include_crash', '1');
		const qs = params.toString();
		return this.request<DevLogQueryResponse>(`/api/v1/dev/logs${qs ? `?${qs}` : ''}`);
	}

	async getProfileToolbelt(profile: string): Promise<ProfileToolbelt> {
		return this.request<ProfileToolbelt>(
			`/api/v1/profiles/${encodeURIComponent(profile)}/toolbelt`
		);
	}

	async setToolbeltItem(
		profile: string,
		kind: ToolbeltItemKind,
		name: string,
		enabled: boolean
	): Promise<ProfileToolbelt> {
		return this.request<ProfileToolbelt>(
			`/api/v1/profiles/${encodeURIComponent(profile)}/toolbelt/${encodeURIComponent(kind)}`,
			{
				method: 'POST',
				body: JSON.stringify({ name, enabled })
			}
		);
	}

	async setResourceSharing(
		profile: string,
		resource: 'mcp' | 'skills',
		action: 'share' | 'isolate' | 'toggle'
	): Promise<unknown> {
		return this.request(
			`/api/v1/profiles/${encodeURIComponent(profile)}/sharing/${encodeURIComponent(resource)}`,
			{
				method: 'POST',
				body: JSON.stringify({ action })
			}
		);
	}
}
