import type {
	SwarmAccountHistoryEntry,
	SwarmBoardMessage,
	SwarmExecutionMeta,
	SwarmMember,
	SwarmMemberState
} from '$lib/types';

export const SWARM_SSE_EVENT_TYPES = new Set<string>([
	'swarm_board_post',
	'swarm_member_state',
	'swarm_failover',
	'swarm_plan_updated',
	'swarm_completed'
]);

export function isSwarmSseEvent(type: string): boolean {
	return SWARM_SSE_EVENT_TYPES.has(type);
}

export function extractSwarmIdFromEvent(data: unknown): string | null {
	if (!data || typeof data !== 'object') return null;
	const raw = (data as { swarm_id?: unknown }).swarm_id;
	return typeof raw === 'string' && raw.trim() ? raw.trim() : null;
}

export function formatFailoverTrail(entries: SwarmAccountHistoryEntry[] | undefined): string {
	if (!entries || entries.length === 0) return '';
	return entries.map((e) => `${e.profile} (${e.outcome || 'unknown'})`).join(' → ');
}

export function formatExecutionFailover(execution: SwarmExecutionMeta | undefined): string | null {
	if (!execution?.failover_from) return null;
	const reason = execution.failover_reason?.trim();
	const to = execution.profile?.trim() || 'next';
	if (reason) return `${execution.failover_from} → ${reason} → ${to}`;
	return `${execution.failover_from} → ${to}`;
}

export function countMemberFailovers(member: SwarmMember): number {
	const history = member.account_history;
	if (!history || history.length <= 1) return 0;
	let transitions = 0;
	for (let i = 1; i < history.length; i += 1) {
		if (history[i].profile !== history[i - 1].profile) {
			transitions += 1;
		}
	}
	return transitions;
}

export function countFailovers(members: Record<string, SwarmMember> | undefined): number {
	if (!members) return 0;
	let total = 0;
	for (const member of Object.values(members)) {
		total += countMemberFailovers(member);
	}
	return total;
}

const STATE_ORDER: Record<SwarmMemberState, number> = {
	working: 0,
	waiting: 1,
	stopped: 2,
	killed: 3
};

export function sortSwarmMembers(
	members: Record<string, SwarmMember> | undefined,
	includeKilled: boolean
): SwarmMember[] {
	if (!members) return [];
	return Object.values(members)
		.filter((m) => includeKilled || (!m.killed && m.state !== 'killed'))
		.sort((a, b) => {
			if (a.role === 'coordinator' && b.role !== 'coordinator') return -1;
			if (b.role === 'coordinator' && a.role !== 'coordinator') return 1;
			const aKilled = a.killed || a.state === 'killed';
			const bKilled = b.killed || b.state === 'killed';
			if (aKilled !== bKilled) return aKilled ? 1 : -1;
			const stateDiff = (STATE_ORDER[a.state] ?? 9) - (STATE_ORDER[b.state] ?? 9);
			if (stateDiff !== 0) return stateDiff;
			return a.name.localeCompare(b.name);
		});
}

export interface TextSegment {
	type: 'text' | 'seq';
	value: string;
	seq?: number;
}

const SEQ_REF_RE = /#(\d+)\b/g;

export function parseMessageSegments(text: string): TextSegment[] {
	if (!text) return [];
	const segments: TextSegment[] = [];
	let lastIndex = 0;
	SEQ_REF_RE.lastIndex = 0;
	let match: RegExpExecArray | null;
	while ((match = SEQ_REF_RE.exec(text)) !== null) {
		if (match.index > lastIndex) {
			segments.push({ type: 'text', value: text.slice(lastIndex, match.index) });
		}
		const seq = Number(match[1]);
		if (Number.isInteger(seq) && seq > 0) {
			segments.push({ type: 'seq', value: match[0], seq });
		} else {
			segments.push({ type: 'text', value: match[0] });
		}
		lastIndex = match.index + match[0].length;
	}
	if (lastIndex < text.length) {
		segments.push({ type: 'text', value: text.slice(lastIndex) });
	}
	return segments;
}

export function mergeMessages(
	existing: SwarmBoardMessage[],
	incoming: SwarmBoardMessage[],
	mode: 'replace' | 'append' | 'prepend'
): SwarmBoardMessage[] {
	if (mode === 'replace') {
		return [...incoming].sort((a, b) => a.seq - b.seq);
	}
	const combined = mode === 'prepend' ? [...incoming, ...existing] : [...existing, ...incoming];
	const bySeq = new Map<number, SwarmBoardMessage>();
	for (const msg of combined) {
		bySeq.set(msg.seq, msg);
	}
	return [...bySeq.values()].sort((a, b) => a.seq - b.seq);
}
