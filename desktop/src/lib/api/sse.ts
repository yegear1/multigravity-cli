import type { SSEEventPayload } from '$lib/types';

const EVENT_TYPES: SSEEventPayload['type'][] = [
	'init',
	'profiles',
	'quota',
	'alerts',
	'agent_state',
	'hubs',
	'auth',
	'action',
	'ping',
	'swarm_board_post',
	'swarm_member_state',
	'swarm_failover',
	'swarm_plan_updated',
	'swarm_completed'
];

export interface EventStreamHandlers {
	onEvent: (event: SSEEventPayload) => void;
	onStatus?: (connected: boolean) => void;
}

export function subscribeEventStream(url: string, handlers: EventStreamHandlers): () => void {
	if (typeof EventSource === 'undefined') {
		handlers.onStatus?.(false);
		return () => {};
	}

	let closed = false;
	let source: EventSource | null = null;
	let retryTimer: ReturnType<typeof setTimeout> | null = null;
	let attempt = 0;

	const connect = () => {
		if (closed) return;
		source = new EventSource(url);

		source.onopen = () => {
			attempt = 0;
			handlers.onStatus?.(true);
		};

		source.onerror = () => {
			handlers.onStatus?.(false);
			source?.close();
			source = null;
			if (closed) return;
			const delay = Math.min(8000, 600 * 2 ** Math.min(attempt, 4));
			attempt += 1;
			retryTimer = setTimeout(connect, delay);
		};

		for (const type of EVENT_TYPES) {
			source.addEventListener(type, (evt) => {
				const raw = (evt as MessageEvent<string>).data;
				let data: unknown = raw;
				if (raw) {
					try {
						data = JSON.parse(raw);
					} catch {
						data = raw;
					}
				}
				handlers.onEvent({ type, data });
			});
		}

		source.onmessage = (evt) => {
			const raw = evt.data;
			if (!raw) return;
			try {
				const parsed = JSON.parse(raw) as { type?: string; data?: unknown };
				if (parsed.type && EVENT_TYPES.includes(parsed.type as SSEEventPayload['type'])) {
					handlers.onEvent({
						type: parsed.type as SSEEventPayload['type'],
						data: parsed.data ?? parsed
					});
				}
			} catch {
				// Ignore non-JSON heartbeat payloads
			}
		};
	};

	connect();

	return () => {
		closed = true;
		if (retryTimer) clearTimeout(retryTimer);
		source?.close();
		handlers.onStatus?.(false);
	};
}
