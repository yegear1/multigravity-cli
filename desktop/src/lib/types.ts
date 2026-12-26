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
		| 'init'
		| 'profiles'
		| 'quota'
		| 'alerts'
		| 'agent_state'
		| 'hubs'
		| 'auth'
		| 'action'
		| 'ping'
		| 'swarm_board_post'
		| 'swarm_member_state'
		| 'swarm_failover'
		| 'swarm_plan_updated'
		| 'swarm_completed';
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

// --- Swarm types (mirrors internal/swarm/types.go & internal/server/routes_swarm.go) ---

export type SwarmStatus = 'active' | 'completed' | 'cancelled';

export type SwarmMemberRole = 'coordinator' | 'worker' | 'verifier' | 'monitor';

export type SwarmMemberState = 'waiting' | 'working' | 'stopped' | 'killed';

export type SwarmWakeMode = 'mentions' | 'anything';

export type SwarmProfilePolicy = 'auto' | 'pool_round_robin' | 'gateway' | 'pinned';

export type SwarmMessageKind = 'post' | 'control' | 'system';

export type SwarmControlOp = 'create' | 'subscribe' | 'unsubscribe' | 'archive';

export type SwarmWorkspaceMode = 'worktree' | 'mirror' | 'inherit';

export type SwarmTab = 'overview' | 'board' | 'members';

export interface SwarmMemberCounts {
	total: number;
	waiting: number;
	working: number;
	stopped: number;
	killed: number;
}

export interface SwarmChannel {
	name: string;
	topic?: string;
	created_by?: string;
	archived: boolean;
}

export interface SwarmSummary {
	id: string;
	title: string;
	repo_path: string;
	status: SwarmStatus;
	head: number;
	member_counts: SwarmMemberCounts;
	active_profiles: string[];
	channels: SwarmChannel[];
	created_at: string;
	updated_at: string;
}

export interface SwarmControlPayload {
	op: SwarmControlOp;
	channel: string;
	topic?: string;
	members?: string[];
	prev?: Record<string, string[]>;
	next?: Record<string, string[]>;
}

export interface SwarmExecutionMeta {
	task_id?: string;
	profile?: string;
	model?: string;
	agent_type?: string;
	failover_from?: string;
	failover_reason?: string;
	tokens_used?: number;
	duration_seconds?: number;
}

export interface SwarmArtifactRef {
	type: string;
	path?: string;
	caption?: string;
	task_id?: string;
	files_changed?: number;
	additions?: number;
	deletions?: number;
}

export interface SwarmBoardMessage {
	seq: number;
	agent: string;
	channel?: string;
	text: string;
	time: string;
	kind: SwarmMessageKind;
	mentions: string[];
	all: boolean;
	channel_mentions: string[];
	control: SwarmControlPayload | null;
	execution?: SwarmExecutionMeta;
	artifacts?: SwarmArtifactRef[];
}

export interface SwarmAccountHistoryEntry {
	seq: number;
	task_id?: string;
	profile: string;
	model?: string;
	outcome: string;
	at: string;
}

export interface SwarmMemberFailure {
	kind: string;
	message: string;
	at: string;
	task_id?: string;
}

export interface SwarmMember {
	name: string;
	role: SwarmMemberRole;
	brief_seq?: number;
	state: SwarmMemberState;
	wake_mode: SwarmWakeMode;
	wait_since: number;
	last_read_seq: number;
	last_post_seq: number;
	channels: string[];
	workspace_mode?: SwarmWorkspaceMode;
	worktree_id?: string;
	worktree_path?: string;
	branch?: string;
	paths?: string[];
	read?: string[];
	verify?: string;
	agent_type?: string;
	model?: string;
	profile_policy: SwarmProfilePolicy;
	preferred_profiles?: string[];
	exclude_profiles?: string[];
	active_profile: string;
	active_task_id?: string;
	retry_count?: number;
	account_history?: SwarmAccountHistoryEntry[];
	failure: SwarmMemberFailure | null;
	killed: boolean;
}

export interface SwarmRoster {
	version: number;
	id: string;
	title: string;
	repo_path: string;
	base_commit?: string;
	status: SwarmStatus;
	created_at: string;
	updated_at: string;
	channels: SwarmChannel[];
	default_model?: string;
	gateway_url?: string;
	members: Record<string, SwarmMember>;
}

export interface SwarmPlanGoal {
	title: string;
	line: string;
}

export interface SwarmPlanThread {
	id: string;
	title: string;
	goal: string;
	tasks: string[];
}

export interface SwarmPlan {
	version: number;
	goal: SwarmPlanGoal;
	tasks: Record<string, string>;
	threads: SwarmPlanThread[];
	updated_at: string;
}

export interface SwarmDetailResponse {
	id: string;
	repo_path?: string;
	title?: string;
	status?: SwarmStatus;
	head: number;
	etag: string;
	unchanged: boolean;
	delta?: boolean;
	roster?: SwarmRoster;
	plan?: SwarmPlan;
	messages?: SwarmBoardMessage[];
	member_counts?: SwarmMemberCounts;
	active_profiles?: string[];
	stalled?: string[];
}

export interface SwarmMessagesResponse {
	head: number;
	messages: SwarmBoardMessage[];
}

export interface SwarmAddMemberInput {
	name: string;
	role?: SwarmMemberRole;
	brief: string;
	wake_mode?: SwarmWakeMode;
	channels?: string[];
	workspace_mode?: SwarmWorkspaceMode;
	worktree_id?: string;
	worktree_path?: string;
	branch?: string;
	paths?: string[];
	read?: string[];
	verify?: string;
	agent_type?: string;
	model?: string;
	profile_policy?: SwarmProfilePolicy;
	preferred_profiles?: string[];
	exclude_profiles?: string[];
	n?: number;
	tasks?: string[];
}

export interface SwarmAddMemberResponse {
	added: string[];
	members: SwarmMember[];
	brief_seqs: number[];
}

export interface SwarmCreateInput {
	id?: string;
	title: string;
	repo_path?: string;
	default_model?: string;
	profile_policy?: SwarmProfilePolicy;
	gateway_url?: string;
	plan?: SwarmPlan;
	members?: SwarmAddMemberInput[];
}

export interface SwarmCreateResponse {
	id: string;
	dir: string;
	status: SwarmStatus;
	roster: SwarmRoster;
}

export interface SwarmUpdateInput {
	title?: string;
	status?: SwarmStatus;
	plan?: SwarmPlan;
}

export interface SwarmUpdateResponse {
	id: string;
	title: string;
	status: SwarmStatus;
	updated_at: string;
	roster: SwarmRoster;
	plan?: SwarmPlan;
}

export interface SwarmDeleteResponse {
	id: string;
	deleted: boolean;
	pruned_worktrees: string[];
}

export interface SwarmUpdateMemberInput {
	actor?: string;
	model?: string;
	profile_policy?: SwarmProfilePolicy;
	preferred_profiles?: string[];
	subscribe_channels?: string[];
	unsubscribe_channels?: string[];
}

export interface SwarmUpdateMemberResponse {
	member: SwarmMember;
	quota_bucket?: string;
}

export interface SwarmKillMemberResponse {
	id: string;
	name: string;
	killed: boolean;
	pruned_worktree: boolean;
}

export interface SwarmPostMessageInput {
	agent?: string;
	channel?: string;
	text: string;
	artifacts?: SwarmArtifactRef[];
}

export interface SwarmPostMessageResponse {
	seq: number;
	woken: string[];
	message: SwarmBoardMessage;
}

export interface SwarmCreateChannelInput {
	actor?: string;
	name: string;
	topic?: string;
}

export interface SwarmCreateChannelResponse {
	seq: number;
	channel: string;
	message: SwarmBoardMessage;
}

export interface SwarmArchiveChannelResponse {
	seq: number;
	channel: string;
	archived: boolean;
	message: SwarmBoardMessage;
}

export interface SwarmApplyInput {
	dry_run?: boolean;
	no_prune?: boolean;
	three_way?: boolean;
}

export interface SwarmApplyResult {
	task_id: string;
	worktree_id: string;
	base_repo_path: string;
	files_applied: number;
	additions: number;
	deletions: number;
	dry_run: boolean;
	pruned: boolean;
}

export interface SwarmMemberMetrics {
	name: string;
	profile?: string;
	model?: string;
	turns: number;
	completed_turns: number;
	failed_turns: number;
	failovers: number;
	tokens_used: number;
	cached_tokens: number;
	additions: number;
	deletions: number;
	first_pass_rate?: number | null;
	cache_hit_rate?: number | null;
}

export interface SwarmMetrics {
	swarm_id?: string;
	total_turns: number;
	completed_turns: number;
	failed_turns: number;
	failover_count: number;
	total_tokens: number;
	cached_tokens: number;
	used_tokens: number;
	wasted_tokens: number;
	total_additions: number;
	total_deletions: number;
	first_pass_rate?: number | null;
	self_heal_rate?: number | null;
	cache_hit_rate?: number | null;
	value_retention_rate?: number | null;
	members: SwarmMemberMetrics[];
}
