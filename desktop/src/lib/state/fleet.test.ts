import { describe, expect, it } from 'vitest';
import {
	applySSEPayload,
	averagePoolQuota,
	buildAwaySummary,
	buildQuotaMap,
	countByAttention,
	groupSessionsByProject,
	needsFailoverBanner,
	normalizeHub,
	parseQuotaSummary,
	rankFailoverCandidates,
	resolveHubAttention,
	resolveSessionAttention,
	rollupAttention,
	totalHubRamMb
} from '$lib/state/fleet';
import { formatTokens } from '$lib/utils/format';
import type {
	AgentSession,
	HubInstance,
	ProfileInfo,
	QuotaServerPayload,
	WorktreeInfo
} from '$lib/types';

function makeSession(overrides: Partial<AgentSession> = {}): AgentSession {
	return {
		id: 's1',
		profile: 'work',
		agent_type: 'agy',
		command: 'agy',
		cwd: '/repo/alpha',
		status: 'running',
		exit_code: 0,
		pid: 1234,
		created_at: '2026-12-24T10:00:00Z',
		started_at: '2026-12-24T10:00:00Z',
		rows: 24,
		cols: 80,
		...overrides
	};
}

function makeProfile(name: string, email = ''): ProfileInfo {
	return {
		name,
		path: `/profiles/${name}`,
		is_running: true,
		type: 'auth-only',
		email
	};
}

describe('attention rollup', () => {
	it('prioritizes blocked > quota_exhausted > working > done > idle', () => {
		expect(rollupAttention([])).toBe('idle');
		expect(rollupAttention(['idle', 'done'])).toBe('done');
		expect(rollupAttention(['done', 'working'])).toBe('working');
		expect(rollupAttention(['working', 'quota_exhausted'])).toBe('quota_exhausted');
		expect(rollupAttention(['quota_exhausted', 'blocked'])).toBe('blocked');
	});

	it('marks session as quota_exhausted when account quota is exhausted', () => {
		const qMap = buildQuotaMap([{ profile: 'work', five_hour_pct: 0, weekly_pct: 20 }]);
		expect(resolveSessionAttention(makeSession({ profile: 'work' }), qMap)).toBe('quota_exhausted');
		expect(needsFailoverBanner(makeSession({ profile: 'work' }), qMap.get('work'))).toBe(true);
	});

	it('counts sessions by resolved attention state', () => {
		const qMap = buildQuotaMap([{ profile: 'low', five_hour_pct: 0 }]);
		const counts = countByAttention(
			[
				makeSession({ id: 'a', attention_state: 'blocked' }),
				makeSession({ id: 'b', profile: 'low' }),
				makeSession({ id: 'c', status: 'running' }),
				makeSession({ id: 'd', status: 'exited' })
			],
			qMap
		);
		expect(counts).toEqual({
			blocked: 1,
			quota_exhausted: 1,
			working: 1,
			done: 1,
			idle: 0
		});
	});
});

describe('quota parsing and failover ranking', () => {
	it('parses Go ActiveServer quota buckets into 5h and weekly percentages', () => {
		const payload: QuotaServerPayload = {
			profile: 'alpha',
			data: {
				response: {
					groups: [
						{
							displayName: 'Pro',
							buckets: [
								{
									bucketId: 'b1',
									displayName: '5h rolling',
									remainingFraction: 0.72,
									windowType: '5h',
									resetTime: '2026-12-24T15:00:00Z'
								},
								{
									bucketId: 'b2',
									displayName: 'Weekly',
									remainingFraction: 0.41,
									windowType: 'weekly'
								}
							]
						}
					]
				}
			}
		};
		const summary = parseQuotaSummary(payload);
		expect(summary.fiveHourPct).toBe(72);
		expect(summary.weeklyPct).toBe(41);
		expect(summary.effectivePct).toBe(41);
		expect(summary.exhausted).toBe(false);
		expect(summary.low).toBe(false);
	});

	it('ranks healthy highest-quota candidates ahead of excluded or critical profiles', () => {
		const profiles = [
			makeProfile('source', 'src@example.com'),
			makeProfile('critical', 'crit@example.com'),
			makeProfile('mid', 'mid@example.com'),
			makeProfile('best', 'best@example.com')
		];
		const qMap = buildQuotaMap([
			{ profile: 'source', five_hour_pct: 2 },
			{ profile: 'critical', five_hour_pct: 4 },
			{ profile: 'mid', five_hour_pct: 48 },
			{ profile: 'best', five_hour_pct: 91 }
		]);

		const ranked = rankFailoverCandidates(profiles, qMap, 'source');
		expect(ranked.map((r) => r.profile)).toEqual(['best', 'mid', 'critical']);
		expect(ranked[0].healthy).toBe(true);
		expect(ranked[2].healthy).toBe(false);
		expect(averagePoolQuota(qMap.values())).toBe(36);
	});
});

describe('project grouping, away summary, and SSE updates', () => {
	it('groups sessions by project/worktree and sorts highest attention first', () => {
		const worktrees: WorktreeInfo[] = [
			{ id: 'wt-1', repo_path: '/repo/a', path: '/repo/a', branch: 'main', status: 'active' }
		];
		const groups = groupSessionsByProject(
			[
				makeSession({ id: 's1', cwd: '/repo/a', status: 'running' }),
				makeSession({ id: 's2', cwd: '/repo/b', attention_state: 'blocked' })
			],
			worktrees,
			[],
			new Map()
		);
		expect(groups[0].name).toBe('b');
		expect(groups[0].attentionCount).toBe(1);
		expect(groups[1].branch).toBe('main');
	});

	it('builds away summary containing blocked, quota_exhausted, and done sessions', () => {
		const summary = buildAwaySummary(
			[
				makeSession({ id: 's1', attention_state: 'blocked', label: 'fix-auth' }),
				makeSession({ id: 's2', status: 'exited', label: 'build-ok' }),
				makeSession({ id: 's3', status: 'running', label: 'active' })
			],
			new Map(),
			12
		);
		expect(summary.awayMinutes).toBe(12);
		expect(summary.blockedCount).toBe(1);
		expect(summary.doneCount).toBe(1);
		expect(summary.items.map((i) => i.sessionId)).toEqual(['s1', 's2']);
	});

	it('applies SSE init, quota, and incremental agent_state updates', () => {
		const base = {
			profiles: [],
			quotas: [],
			sessions: [makeSession({ id: 's1', label: 'old' })]
		};
		const updated = applySSEPayload('agent_state', makeSession({ id: 's1', label: 'new' }), base);
		expect(updated.sessions?.[0].label).toBe('new');

		const added = applySSEPayload('agent_state', makeSession({ id: 's2', label: 'second' }), base);
		expect(added.sessions).toHaveLength(2);

		const init = applySSEPayload(
			'init',
			{ profiles: [makeProfile('p1')], quota: [{ profile: 'p1', five_hour_pct: 80 }] },
			base
		);
		expect(init.profiles?.[0].name).toBe('p1');
		expect(init.quotas?.[0].profile).toBe('p1');

		const goFleetQuota = applySSEPayload(
			'quota',
			{
				profiles: [
					{
						name: 'acct-a',
						quota_known: true,
						five_hour_fraction: 0.64,
						weekly_fraction: 0.88,
						five_hour_reset_at: '2026-12-24T16:00:00Z'
					}
				]
			},
			base
		);
		expect(goFleetQuota.quotas?.[0].profile).toBe('acct-a');
		expect(goFleetQuota.quotas?.[0].five_hour_pct).toBe(64);
		expect(goFleetQuota.quotas?.[0].weekly_pct).toBe(88);
		expect(goFleetQuota.quotas?.[0].reset_5h).toBe('2026-12-24T16:00:00Z');

		const goSession = applySSEPayload(
			'agent_state',
			{
				...makeSession({ id: 's3' }),
				memory_bytes: 52428800,
				cpu_percent: 12.5,
				unseen_done: true,
				attention_state: 'exited'
			},
			base
		);
		const s3 = goSession.sessions?.find((s) => s.id === 's3');
		expect(s3?.ram_mb).toBe(50);
		expect(s3?.cpu_pct).toBe(12.5);
		expect(s3?.unseen).toBe(true);
		expect(s3?.attention_state).toBe('done');
	});

	it('applies SSE hubs events and init.hubs, and resolves hub quota health', () => {
		const hub: HubInstance = {
			profile: 'work-pro',
			url: 'http://127.0.0.1:4100',
			embed_url: 'http://127.0.0.1:4101',
			port: 4100,
			embed_port: 4101,
			pid: 4242,
			cwd: '/repo/deck',
			started_at: '2026-12-24T12:00:00Z'
		};
		const base = { profiles: [], quotas: [], sessions: [], hubs: [] };

		const hubsPatch = applySSEPayload('hubs', [hub], base);
		expect(hubsPatch.hubs).toEqual([hub]);

		const initPatch = applySSEPayload('init', { hubs: [hub] }, base);
		expect(initPatch.hubs).toEqual([hub]);

		const qMap = buildQuotaMap([
			{ profile: 'ok', five_hour_pct: 60 },
			{ profile: 'low', five_hour_pct: 4 },
			{ profile: 'empty', five_hour_pct: 0 }
		]);
		expect(resolveHubAttention(qMap.get('ok'))).toBe('done');
		expect(resolveHubAttention(qMap.get('low'))).toBe('quota_exhausted');
		expect(resolveHubAttention(qMap.get('empty'))).toBe('blocked');
	});

	it('normalizes hub memory/CPU metrics, sums hub RAM, and formats token counts', () => {
		const rawHub = normalizeHub({
			profile: 'work-pro',
			url: 'http://127.0.0.1:4100',
			embed_url: 'http://127.0.0.1:4101',
			port: 4100,
			embed_port: 4101,
			pid: 4242,
			started_at: '2026-12-24T12:00:00Z',
			memory_bytes: 268435456,
			cpu_percent: 14.2
		});
		expect(rawHub.ram_mb).toBe(256);
		expect(rawHub.cpu_pct).toBe(14.2);
		expect(totalHubRamMb([rawHub, { ...rawHub, profile: 'other', ram_mb: 128 }])).toBe(384);

		expect(formatTokens(null)).toBe('—');
		expect(formatTokens(0)).toBe('0');
		expect(formatTokens(850)).toBe('850');
		expect(formatTokens(12500)).toBe('12.5k');
		expect(formatTokens(1500000)).toBe('1.5M');
	});
});
