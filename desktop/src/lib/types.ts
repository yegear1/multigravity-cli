export type AttentionState = 'blocked' | 'quota_exhausted' | 'working' | 'done' | 'idle';

export type StageMode = 'dashboard' | 'grid' | 'master' | 'focus';

export type StageKind = 'hub' | 'terminal';

export interface HubInstance {
	profile: string;
	url: string;
	embed_url: string;
	port: number;
	embed_port: number;
	pid: number;
	cwd?: string;
	started_at: string;
	memory_bytes?: number;
	ram_mb?: number;
	cpu_pct?: number;
}

export type FailoverMode = 'handoff' | 'warm_db';

export interface DaemonConfig {
	base_url: string;
	token: string;
	managed: boolean;
	binary_found: boolean;
	error?: string | null;
}

export interface ProfileInfo {
	name: string;
	path: string;
	is_running: boolean;
	pids?: number[];
	type: 'full' | 'auth-only' | string;
	last_used?: string;
	size?: string;
	size_bytes?: number;
	color?: string;
	email?: string;
	hub_running?: boolean;
}

export interface CreateProfileInput {
	name: string;
	auth_only: boolean;
	color?: string;
}

export interface AuthProfileStatus {
	profile: string;
	authenticated: boolean;
	email?: string;
	expires_at?: string;
	provider?: string;
	error?: string;
}

export interface QuotaBucket {
	bucketId: string;
	displayName: string;
	description?: string;
	remainingFraction: number;
	resetTime?: string;
	windowType?: string;
}

export interface QuotaGroup {
	displayName: string;
	description?: string;
	buckets: QuotaBucket[];
}

export interface QuotaServerPayload {
	profile: string;
	pid?: number;
	port?: number;
	quota_known?: boolean;
	five_hour_pct?: number;
	weekly_pct?: number;
	reset_5h?: string;
	reset_weekly?: string;
	email?: string;
	error?: string;
	data?: {
		response?: {
			groups?: QuotaGroup[];
		};
	};
}

export interface ProfileQuotaSummary {
	profile: string;
	known: boolean;
	fiveHourPct: number | null;
	weeklyPct: number | null;
	effectivePct: number | null;
	reset5h: string | null;
	resetWeekly: string | null;
	exhausted: boolean;
	low: boolean;
}

export interface RouteCandidate {
	profile: string;
	email?: string;
	score: number;
	remaining_pct: number;
	five_hour_pct?: number | null;
	weekly_pct?: number | null;
	healthy: boolean;
	reason?: string;
}

export interface AgentSession {
	id: string;
	profile: string;
	agent_type: string;
	command: string;
	args?: string[];
	cwd: string;
	worktree_id?: string;
	repo_path?: string;
	sandbox?: boolean;
	role?: string;
	label?: string;
	status: 'running' | 'stopped' | 'exited' | 'failed';
	attention_state?: AttentionState;
	attention_reason?: string;
	exit_code: number;
	pid: number;
	ram_mb?: number;
	cpu_pct?: number;
	conversation_id?: string;
	created_at: string;
	started_at: string;
	ended_at?: string | null;
	rows: number;
	cols: number;
	unseen?: boolean;
}

export interface CreateSessionInput {
	profile: string;
	agent_type?: string;
	command?: string;
	args?: string[];
	cwd?: string;
	worktree_id?: string;
	repo_path?: string;
	role?: string;
	label?: string;
	rows?: number;
	cols?: number;
}

export interface HandoffInput {
	target_profile: string;
	mode: FailoverMode;
	note?: string;
}

export interface WorktreeInfo {
	id: string;
	repo_path: string;
	path: string;
	branch: string;
	base_commit?: string;
	head_commit?: string;
	created_at?: string;
	profile?: string;
	task_id?: string;
	status: string;
	color?: string;
}

export interface WorktreeStatus {
	worktree: WorktreeInfo;
	is_clean: boolean;
	modified_files?: string[];
	untracked_files?: string[];
	commits_ahead: number;
	commits_behind: number;
}

export interface DeckLayout {
	id: string;
	name: string;
	mode: StageMode;
	session_ids: string[];
	primary_session_id?: string;
	projects?: string[];
	updated_at?: string;
}

export interface SSEEventPayload {
	type:
		'init' | 'profiles' | 'quota' | 'alerts' | 'agent_state' | 'hubs' | 'auth' | 'action' | 'ping';
	data: unknown;
}

export interface ProjectGroup {
	id: string;
	name: string;
	path: string;
	color: string;
	worktreeId?: string;
	branch?: string;
	sessions: AgentSession[];
	attentionCount: number;
	topState: AttentionState;
}

export interface AwaySummary {
	awayMinutes: number;
	blockedCount: number;
	quotaCount: number;
	doneCount: number;
	items: { sessionId: string; label: string; profile: string; state: AttentionState }[];
}

export interface UIThemeSnapshot {
	theme: 'dark' | 'light' | 'system';
	palette: string;
	scheme: 'dark' | 'light';
	accent: string;
	font: string;
	density: 'comfortable' | 'compact';
	motion: 'full' | 'snappy' | 'off';
	textScale: number;
	reduceTransparency: boolean;
	underlineLinks: boolean;
	contrast: 'normal' | 'high';
	solid: boolean;
}

export type DevLogEntryLevel = 'trace' | 'debug' | 'info' | 'warn' | 'error';

export interface DevLogRecord {
	id: number;
	ts_ms: number;
	last_ts_ms?: number;
	level: DevLogEntryLevel;
	source: string;
	target: string;
	trace_id?: string;
	message: string;
	repeat_count?: number;
	fields?: Record<string, string>;
}

export interface DevLogCounts {
	error: number;
	warn: number;
	info: number;
	debug: number;
	trace: number;
}

export interface DevLogCrashTail {
	file: string;
	lines: number;
	truncated?: boolean;
	content: string;
}

export interface DevLogQuery {
	level?: string;
	source?: string;
	trace_id?: string;
	since_id?: number;
	limit?: number;
	include_crash?: boolean;
}

export interface DevLogQueryResponse {
	entries: DevLogRecord[];
	latest_id: number;
	buffered: number;
	capacity: number;
	dropped: number;
	totals: DevLogCounts;
	previous_crash?: DevLogCrashTail;
}

export type ToolbeltItemKind = 'mcp' | 'skills' | 'plugins';

export interface ToolbeltCheck {
	name: string;
	status: 'ok' | 'warning' | 'error' | string;
	message: string;
	detail?: string;
}

export interface ToolbeltServer {
	id?: string;
	name: string;
	source: string;
	transport: string;
	command?: string;
	url?: string;
	status: 'ok' | 'warning' | 'error' | string;
	detail?: string;
	disabled?: boolean;
}

export interface ToolbeltSkill {
	id?: string;
	name: string;
	source: string;
	description?: string;
	path: string;
	status: 'ok' | 'warning' | 'error' | string;
	detail?: string;
	disabled?: boolean;
}

export interface ToolbeltPlugin {
	id?: string;
	name: string;
	source: string;
	path: string;
	status: 'ok' | 'warning' | 'error' | string;
	detail?: string;
	disabled?: boolean;
}

export interface ProfileToolbelt {
	profile: string;
	mcp_mode: string;
	skills_mode: string;
	disabled_mcp: string[];
	disabled_skills: string[];
	disabled_plugins: string[];
	servers: ToolbeltServer[];
	skills: ToolbeltSkill[];
	plugins: ToolbeltPlugin[];
	checks: ToolbeltCheck[];
	errors: number;
	warnings: number;
	healthy: boolean;
}

export interface ProfileStat {
	name: string;
	size: string;
	extension_count: number;
}

export interface ProfileStatsReport {
	profiles: ProfileStat[];
	total_size: string;
}

export interface QuotaHistoryBucketPoint {
	bucket_id: string;
	display_name?: string;
	window_type?: string;
	remaining_fraction: number;
	reset_time?: string;
}

export interface QuotaHistoryTokenPoint {
	model?: string;
	prompt_tokens: number;
	completion_tokens: number;
	total_tokens: number;
	estimated?: boolean;
}

export interface QuotaHistorySample {
	timestamp: string;
	profile: string;
	source: string;
	trace_id?: string;
	task_id?: string;
	cooldown_until?: string;
	buckets?: QuotaHistoryBucketPoint[];
	tokens?: QuotaHistoryTokenPoint;
}

export interface QuotaHistorySummary {
	samples: number;
	prompt_tokens: number;
	completion_tokens: number;
	total_tokens: number;
	first_timestamp?: string;
	last_timestamp?: string;
	latest_buckets?: QuotaHistoryBucketPoint[];
}

export interface QuotaHistorySeries {
	profile: string;
	samples: QuotaHistorySample[];
	summary: QuotaHistorySummary;
}

export interface QuotaHistoryFleetResponse {
	profiles: QuotaHistorySeries[];
	summary: QuotaHistorySummary;
}
