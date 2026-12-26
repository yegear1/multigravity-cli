import { describe, expect, it } from 'vitest';
import {
	countFailovers,
	extractSwarmIdFromEvent,
	formatExecutionFailover,
	formatFailoverTrail,
	isSwarmSseEvent,
	mergeMessages,
	parseMessageSegments,
	sortSwarmMembers
} from '$lib/state/swarm';
import type { SwarmBoardMessage, SwarmMember } from '$lib/types';

function makeMember(overrides: Partial<SwarmMember> & { name: string }): SwarmMember {
	return {
		role: 'worker',
		state: 'waiting',
		wake_mode: 'mentions',
		wait_since: 0,
		last_read_seq: 0,
		last_post_seq: 0,
		channels: ['main'],
		profile_policy: 'auto',
		active_profile: 'dev-a',
		failure: null,
		killed: false,
		...overrides
	};
}

function makeMessage(seq: number, text = `msg ${seq}`): SwarmBoardMessage {
	return {
		seq,
		agent: 'worker-1',
		channel: 'main',
		text,
		time: '2026-12-26T00:00:00Z',
		kind: 'post',
		mentions: [],
		all: false,
		channel_mentions: [],
		control: null
	};
}

describe('swarm state helpers', () => {
	it('formats account failover history trail accurately', () => {
		expect(formatFailoverTrail(undefined)).toBe('');
		expect(formatFailoverTrail([])).toBe('');
		expect(
			formatFailoverTrail([
				{
					seq: 1,
					profile: 'dev-a',
					outcome: 'rate_limited',
					at: '2026-12-26T00:00:00Z'
				},
				{
					seq: 2,
					profile: 'dev-b',
					outcome: 'completed',
					at: '2026-12-26T00:01:00Z'
				}
			])
		).toBe('dev-a (rate_limited) → dev-b (completed)');
	});

	it('formats execution failover pill from execution metadata', () => {
		expect(formatExecutionFailover(undefined)).toBeNull();
		expect(formatExecutionFailover({ profile: 'dev-a' })).toBeNull();
		expect(
			formatExecutionFailover({
				profile: 'dev-b',
				failover_from: 'dev-a',
				failover_reason: '429'
			})
		).toBe('dev-a → 429 → dev-b');
		expect(
			formatExecutionFailover({
				profile: 'dev-b',
				failover_from: 'dev-a'
			})
		).toBe('dev-a → dev-b');
	});

	it('counts cross-account failover transitions across members', () => {
		const members: Record<string, SwarmMember> = {
			a: makeMember({
				name: 'a',
				account_history: [
					{ seq: 1, profile: 'dev-a', outcome: 'rate_limited', at: '' },
					{ seq: 2, profile: 'dev-b', outcome: 'completed', at: '' }
				]
			}),
			b: makeMember({
				name: 'b',
				account_history: [
					{ seq: 1, profile: 'dev-a', outcome: 'ok', at: '' },
					{ seq: 2, profile: 'dev-a', outcome: 'ok', at: '' },
					{ seq: 3, profile: 'dev-c', outcome: 'rate_limited', at: '' },
					{ seq: 4, profile: 'dev-b', outcome: 'completed', at: '' }
				]
			})
		};
		expect(countFailovers(members)).toBe(3);
	});

	it('sorts coordinator first, then working/waiting/stopped/killed and toggles killed visibility', () => {
		const members: Record<string, SwarmMember> = {
			k1: makeMember({ name: 'k1', state: 'killed', killed: true }),
			w1: makeMember({ name: 'w1', state: 'waiting' }),
			r1: makeMember({ name: 'r1', state: 'working' }),
			s1: makeMember({ name: 's1', state: 'stopped' }),
			coordinator: makeMember({ name: 'coordinator', role: 'coordinator', state: 'waiting' })
		};

		expect(sortSwarmMembers(members, false).map((m) => m.name)).toEqual([
			'coordinator',
			'r1',
			'w1',
			's1'
		]);
		expect(sortSwarmMembers(members, true).map((m) => m.name)).toEqual([
			'coordinator',
			'r1',
			'w1',
			's1',
			'k1'
		]);
	});

	it('parses clickable #seq citations into structured segments', () => {
		expect(parseMessageSegments('See #12 and #4 for details')).toEqual([
			{ type: 'text', value: 'See ' },
			{ type: 'seq', value: '#12', seq: 12 },
			{ type: 'text', value: ' and ' },
			{ type: 'seq', value: '#4', seq: 4 },
			{ type: 'text', value: ' for details' }
		]);
		expect(parseMessageSegments('No citations here')).toEqual([
			{ type: 'text', value: 'No citations here' }
		]);
	});

	it('merges messages without duplicates in sorted sequence order', () => {
		const existing = [makeMessage(3, 'old 3'), makeMessage(4, 'msg 4')];
		const prepended = mergeMessages(existing, [makeMessage(1), makeMessage(2)], 'prepend');
		expect(prepended.map((m) => m.seq)).toEqual([1, 2, 3, 4]);

		const appended = mergeMessages(
			prepended,
			[makeMessage(3, 'updated 3'), makeMessage(5, 'msg 5')],
			'append'
		);
		expect(appended.map((m) => m.seq)).toEqual([1, 2, 3, 4, 5]);
		expect(appended.find((m) => m.seq === 3)?.text).toBe('updated 3');
	});

	it('identifies swarm SSE event types and extracts swarm_id', () => {
		expect(isSwarmSseEvent('swarm_board_post')).toBe(true);
		expect(isSwarmSseEvent('swarm_member_state')).toBe(true);
		expect(isSwarmSseEvent('swarm_failover')).toBe(true);
		expect(isSwarmSseEvent('swarm_plan_updated')).toBe(true);
		expect(isSwarmSseEvent('swarm_completed')).toBe(true);
		expect(isSwarmSseEvent('quota')).toBe(false);
		expect(extractSwarmIdFromEvent({ swarm_id: 'alpha-1' })).toBe('alpha-1');
		expect(extractSwarmIdFromEvent({})).toBeNull();
		expect(extractSwarmIdFromEvent(null)).toBeNull();
	});
});
