import type {
	AgentSession,
	AttentionState,
	AwaySummary,
	HubInstance,
	ProfileInfo,
	ProfileQuotaSummary,
	ProjectGroup,
	QuotaServerPayload,
	RouteCandidate,
	WorktreeInfo
} from '$lib/types';
import { pathBasename } from '$lib/utils/format';

export const ATTENTION_PRIORITY: Record<AttentionState, number> = {
	blocked: 5,
	quota_exhausted: 4,
	working: 3,
	done: 2,
	idle: 1
};

export const ATTENTION_LABELS: Record<AttentionState, string> = {
	blocked: 'aguardando',
	quota_exhausted: 'sem cota',
	working: 'trabalhando',
	done: 'concluído',
	idle: 'ocioso'
};

export const PROJECT_TOKEN_COLORS = [
	'var(--tag-blue)',
	'var(--tag-teal)',
	'var(--tag-violet)',
	'var(--tag-green)',
	'var(--tag-orange)',
	'var(--tag-pink)'
];

export function normalizeHub(raw: unknown): HubInstance {
	const h = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>;
	const memBytes = typeof h.memory_bytes === 'number' ? h.memory_bytes : undefined;
	const ramMb =
		typeof h.ram_mb === 'number'
			? h.ram_mb
			: memBytes !== undefined && memBytes > 0
				? Math.round((memBytes / (1024 * 1024)) * 10) / 10
				: undefined;
	const cpuPct =
		typeof h.cpu_pct === 'number'
			? h.cpu_pct
			: typeof h.cpu_percent === 'number'
				? h.cpu_percent
				: undefined;
	return {
		...(h as unknown as HubInstance),
		ram_mb: ramMb,
		cpu_pct: cpuPct
	};
}

export function normalizeSession(raw: unknown): AgentSession {
	const s = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>;
	const memBytes = typeof s.memory_bytes === 'number' ? s.memory_bytes : undefined;
	const ramMb =
		typeof s.ram_mb === 'number'
			? s.ram_mb
			: memBytes !== undefined && memBytes > 0
				? Math.round((memBytes / (1024 * 1024)) * 10) / 10
				: undefined;
	const cpuPct =
		typeof s.cpu_pct === 'number'
			? s.cpu_pct
			: typeof s.cpu_percent === 'number'
				? s.cpu_percent
				: undefined;
	const unseen =
		typeof s.unseen === 'boolean'
			? s.unseen
			: typeof s.unseen_done === 'boolean'
				? s.unseen_done
				: undefined;
	const rawAttention = s.attention_state as string | undefined;
	const attention_state: AttentionState | undefined =
		rawAttention === 'exited'
			? 'done'
			: rawAttention === 'blocked' ||
				  rawAttention === 'quota_exhausted' ||
				  rawAttention === 'working' ||
				  rawAttention === 'done' ||
				  rawAttention === 'idle'
				? rawAttention
				: undefined;

	return {
		...(s as unknown as AgentSession),
		ram_mb: ramMb,
		cpu_pct: cpuPct,
		unseen,
		attention_state
	};
}

export function normalizeQuotaPayloads(raw: unknown): QuotaServerPayload[] {
	if (!raw) return [];
	if (Array.isArray(raw)) {
		return raw.map((item) => normalizeSingleQuota(item)).filter(Boolean) as QuotaServerPayload[];
	}
	if (typeof raw === 'object') {
		const obj = raw as { profiles?: unknown[]; servers?: unknown[] };
		if (Array.isArray(obj.profiles) && obj.profiles.length > 0) {
			return obj.profiles
				.map((item) => normalizeSingleQuota(item))
				.filter(Boolean) as QuotaServerPayload[];
		}
		if (Array.isArray(obj.servers) && obj.servers.length > 0) {
			return obj.servers
				.map((item) => normalizeSingleQuota(item))
				.filter(Boolean) as QuotaServerPayload[];
		}
	}
	return [];
}

function normalizeSingleQuota(raw: unknown): QuotaServerPayload | null {
	if (!raw || typeof raw !== 'object') return null;
	const item = raw as Record<string, unknown>;
	const profile =
		typeof item.profile === 'string' && item.profile
			? item.profile
			: typeof item.name === 'string'
				? item.name
				: '';
	if (!profile) return null;

	const toPct = (pctKey: string, fracKey: string): number | undefined => {
		if (typeof item[pctKey] === 'number') return item[pctKey] as number;
		if (typeof item[fracKey] === 'number' && item.quota_known !== false) {
			const frac = item[fracKey] as number;
			return Math.round(Math.max(0, Math.min(100, frac * 100)));
		}
		return undefined;
	};

	const known = item.quota_known === true;
	const fiveHourPct = toPct('five_hour_pct', 'five_hour_fraction');
	const weeklyPct = toPct('weekly_pct', 'weekly_fraction');
	const fallbackPct =
		fiveHourPct === undefined && weeklyPct === undefined && known
			? toPct('routing_pct', 'routing_fraction')
			: undefined;

	return {
		...(item as unknown as QuotaServerPayload),
		profile,
		quota_known: known || fiveHourPct !== undefined || weeklyPct !== undefined,
		five_hour_pct: fiveHourPct ?? fallbackPct,
		weekly_pct: weeklyPct,
		reset_5h:
			(typeof item.reset_5h === 'string' ? item.reset_5h : undefined) ??
			(typeof item.five_hour_reset_at === 'string' ? item.five_hour_reset_at : undefined),
		reset_weekly:
			(typeof item.reset_weekly === 'string' ? item.reset_weekly : undefined) ??
			(typeof item.weekly_reset_at === 'string' ? item.weekly_reset_at : undefined)
	};
}

export function resolveSessionAttention(
	session: AgentSession,
	quotaMap?: Map<string, ProfileQuotaSummary>
): AttentionState {
	const quota = quotaMap?.get(session.profile);
	if (session.attention_state === 'blocked') return 'blocked';
	if (session.attention_state === 'quota_exhausted' || quota?.exhausted) {
		return 'quota_exhausted';
	}
	if (session.attention_state) return session.attention_state;
	if (session.status === 'failed') return 'blocked';
	if (session.status === 'exited' || session.status === 'stopped') return 'done';
	return session.status === 'running' ? 'working' : 'idle';
}

export function rollupAttention(states: AttentionState[]): AttentionState {
	if (states.length === 0) return 'idle';
	let top: AttentionState = 'idle';
	for (const state of states) {
		if (ATTENTION_PRIORITY[state] > ATTENTION_PRIORITY[top]) {
			top = state;
		}
	}
	return top;
}

export function countByAttention(
	sessions: AgentSession[],
	quotaMap?: Map<string, ProfileQuotaSummary>
): Record<AttentionState, number> {
	const counts: Record<AttentionState, number> = {
		blocked: 0,
		quota_exhausted: 0,
		working: 0,
		done: 0,
		idle: 0
	};
	for (const s of sessions) {
		counts[resolveSessionAttention(s, quotaMap)] += 1;
	}
	return counts;
}

export function parseQuotaSummary(payload: QuotaServerPayload): ProfileQuotaSummary {
	let fiveHourPct: number | null =
		typeof payload.five_hour_pct === 'number' ? payload.five_hour_pct : null;
	let weeklyPct: number | null = typeof payload.weekly_pct === 'number' ? payload.weekly_pct : null;
	let reset5h: string | null = payload.reset_5h ?? null;
	let resetWeekly: string | null = payload.reset_weekly ?? null;

	const groups = payload.data?.response?.groups ?? [];
	for (const group of groups) {
		for (const bucket of group.buckets ?? []) {
			const pct = Math.round(Math.max(0, Math.min(100, bucket.remainingFraction * 100)));
			const key =
				`${bucket.windowType ?? ''} ${bucket.bucketId} ${bucket.displayName}`.toLowerCase();
			if (key.includes('5h') || key.includes('five') || key.includes('short')) {
				fiveHourPct = fiveHourPct === null ? pct : Math.min(fiveHourPct, pct);
				if (!reset5h && bucket.resetTime) reset5h = bucket.resetTime;
			} else if (key.includes('week') || key.includes('7d') || key.includes('long')) {
				weeklyPct = weeklyPct === null ? pct : Math.min(weeklyPct, pct);
				if (!resetWeekly && bucket.resetTime) resetWeekly = bucket.resetTime;
			} else if (fiveHourPct === null) {
				fiveHourPct = pct;
				if (!reset5h && bucket.resetTime) reset5h = bucket.resetTime;
			} else if (weeklyPct === null) {
				weeklyPct = pct;
				if (!resetWeekly && bucket.resetTime) resetWeekly = bucket.resetTime;
			}
		}
	}

	const vals = [fiveHourPct, weeklyPct].filter((v): v is number => v !== null);
	const effectivePct = vals.length > 0 ? Math.min(...vals) : null;
	const known = vals.length > 0;

	return {
		profile: payload.profile,
		known,
		fiveHourPct,
		weeklyPct,
		effectivePct,
		reset5h,
		resetWeekly,
		exhausted: known && (effectivePct ?? 0) <= 0,
		low: known && (effectivePct ?? 0) <= 5
	};
}

export function buildQuotaMap(payloads: QuotaServerPayload[]): Map<string, ProfileQuotaSummary> {
	const map = new Map<string, ProfileQuotaSummary>();
	for (const item of payloads) {
		map.set(item.profile, parseQuotaSummary(item));
	}
	return map;
}

export function averagePoolQuota(summaries: Iterable<ProfileQuotaSummary>): number | null {
	let sum = 0;
	let count = 0;
	for (const s of summaries) {
		if (s.effectivePct !== null) {
			sum += s.effectivePct;
			count += 1;
		}
	}
	return count > 0 ? Math.round(sum / count) : null;
}

export function totalSessionRamMb(sessions: AgentSession[]): number {
	let total = 0;
	for (const s of sessions) {
		if (typeof s.ram_mb === 'number' && s.ram_mb > 0) total += s.ram_mb;
	}
	return Math.round(total);
}

export function totalHubRamMb(hubs: HubInstance[]): number {
	let total = 0;
	for (const h of hubs) {
		if (typeof h.ram_mb === 'number' && h.ram_mb > 0) total += h.ram_mb;
	}
	return Math.round(total);
}

export function rankFailoverCandidates(
	profiles: ProfileInfo[],
	quotaMap: Map<string, ProfileQuotaSummary>,
	excludeProfile?: string
): RouteCandidate[] {
	const list: RouteCandidate[] = [];
	for (const p of profiles) {
		if (excludeProfile && p.name === excludeProfile) continue;
		const q = quotaMap.get(p.name);
		const remaining = q?.effectivePct ?? 50;
		const healthy = !q?.exhausted && remaining > 5;
		const score = q?.known ? remaining + (healthy ? 20 : -50) : 45;
		list.push({
			profile: p.name,
			email: p.email,
			score,
			remaining_pct: remaining,
			five_hour_pct: q?.fiveHourPct ?? null,
			weekly_pct: q?.weeklyPct ?? null,
			healthy,
			reason: q?.exhausted
				? 'Sem cota disponível'
				: q?.low
					? 'Cota crítica (<= 5%)'
					: q?.known
						? 'Saudável'
						: 'Cota ainda não sincronizada'
		});
	}
	return list.sort((a, b) => {
		if (a.healthy !== b.healthy) return a.healthy ? -1 : 1;
		return b.score - a.score || b.remaining_pct - a.remaining_pct;
	});
}

export function pickBestHealthyProfile(
	profiles: ProfileInfo[],
	quotaMap: Map<string, ProfileQuotaSummary>,
	excludeProfile?: string
): string {
	const ranked = rankFailoverCandidates(profiles, quotaMap, excludeProfile);
	return ranked[0]?.profile ?? profiles[0]?.name ?? '';
}

export function groupSessionsByProject(
	sessions: AgentSession[],
	worktrees: WorktreeInfo[],
	extraProjects: string[],
	quotaMap: Map<string, ProfileQuotaSummary>
): ProjectGroup[] {
	const groups = new Map<string, ProjectGroup>();
	let colorIdx = 0;
	const nextColor = () => {
		const color = PROJECT_TOKEN_COLORS[colorIdx % PROJECT_TOKEN_COLORS.length];
		colorIdx += 1;
		return color;
	};

	const ensure = (path: string, worktree?: WorktreeInfo): ProjectGroup => {
		const key = path || worktree?.repo_path || 'default';
		let g = groups.get(key);
		if (!g) {
			g = {
				id: key,
				name: pathBasename(key),
				path: key,
				color: worktree?.color || nextColor(),
				worktreeId: worktree?.id,
				branch: worktree?.branch,
				sessions: [],
				attentionCount: 0,
				topState: 'idle'
			};
			groups.set(key, g);
		} else if (worktree) {
			g.worktreeId = g.worktreeId ?? worktree.id;
			g.branch = g.branch ?? worktree.branch;
		}
		return g;
	};

	for (const wt of worktrees) {
		ensure(wt.path || wt.repo_path, wt);
	}
	for (const path of extraProjects) {
		if (path) ensure(path);
	}
	for (const s of sessions) {
		const g = ensure(s.cwd || s.repo_path || 'default');
		g.sessions.push(s);
	}

	const result: ProjectGroup[] = [];
	for (const g of groups.values()) {
		const states = g.sessions.map((s) => resolveSessionAttention(s, quotaMap));
		g.attentionCount = states.filter((st) => st === 'blocked' || st === 'quota_exhausted').length;
		g.topState = rollupAttention(states);
		result.push(g);
	}
	return result.sort(
		(a, b) =>
			ATTENTION_PRIORITY[b.topState] - ATTENTION_PRIORITY[a.topState] ||
			a.name.localeCompare(b.name)
	);
}

export function buildAwaySummary(
	sessions: AgentSession[],
	quotaMap: Map<string, ProfileQuotaSummary>,
	awayMinutes: number
): AwaySummary {
	const counts = countByAttention(sessions, quotaMap);
	const items = sessions
		.map((s) => ({
			sessionId: s.id,
			label: s.label || pathBasename(s.cwd),
			profile: s.profile,
			state: resolveSessionAttention(s, quotaMap)
		}))
		.filter(
			(item) =>
				item.state === 'blocked' || item.state === 'quota_exhausted' || item.state === 'done'
		)
		.sort((a, b) => ATTENTION_PRIORITY[b.state] - ATTENTION_PRIORITY[a.state]);
	return {
		awayMinutes,
		blockedCount: counts.blocked,
		quotaCount: counts.quota_exhausted,
		doneCount: counts.done,
		items
	};
}

export function needsFailoverBanner(
	session: AgentSession,
	quota: ProfileQuotaSummary | undefined
): boolean {
	if (session.attention_state === 'blocked' || session.attention_state === 'quota_exhausted') {
		return true;
	}
	return Boolean(quota?.exhausted || quota?.low);
}

export function resolveHubAttention(quota: ProfileQuotaSummary | undefined): AttentionState {
	if (quota?.exhausted) return 'blocked';
	if (quota?.low) return 'quota_exhausted';
	return 'done';
}

export function applySSEPayload(
	eventType: string,
	data: unknown,
	current: {
		profiles: ProfileInfo[];
		quotas: QuotaServerPayload[];
		sessions: AgentSession[];
		hubs?: HubInstance[];
	}
): {
	profiles?: ProfileInfo[];
	quotas?: QuotaServerPayload[];
	sessions?: AgentSession[];
	hubs?: HubInstance[];
} {
	if (eventType === 'profiles' && Array.isArray(data)) {
		return { profiles: data as ProfileInfo[] };
	}
	if (eventType === 'hubs' && Array.isArray(data)) {
		return { hubs: data.map((item) => normalizeHub(item)) };
	}
	if (eventType === 'quota') {
		const normalized = normalizeQuotaPayloads(data);
		if (normalized.length > 0 || Array.isArray(data)) {
			return { quotas: normalized };
		}
	}
	if (eventType === 'agent_state') {
		if (Array.isArray(data)) {
			return { sessions: data.map((item) => normalizeSession(item)) };
		}
		if (data && typeof data === 'object' && 'id' in data) {
			const incoming = normalizeSession(data);
			const exists = current.sessions.some((s) => s.id === incoming.id);
			return {
				sessions: exists
					? current.sessions.map((s) => (s.id === incoming.id ? incoming : s))
					: [incoming, ...current.sessions]
			};
		}
	}
	if (eventType === 'init' && data && typeof data === 'object') {
		const obj = data as {
			profiles?: ProfileInfo[];
			quota?: unknown;
			sessions?: unknown[];
			hubs?: unknown[];
		};
		return {
			profiles: Array.isArray(obj.profiles) ? obj.profiles : undefined,
			quotas: obj.quota !== undefined ? normalizeQuotaPayloads(obj.quota) : undefined,
			sessions: Array.isArray(obj.sessions)
				? obj.sessions.map((item) => normalizeSession(item))
				: undefined,
			hubs: Array.isArray(obj.hubs) ? obj.hubs.map((item) => normalizeHub(item)) : undefined
		};
	}
	return {};
}
