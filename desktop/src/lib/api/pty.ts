import type { ApiClient } from '$lib/api/client';
import { normalizeSession } from '$lib/state/fleet';
import type { AgentSession } from '$lib/types';

export interface PtyCallbacks {
	onData: (chunk: string | Uint8Array) => void;
	onState?: (session: AgentSession) => void;
	onExit?: (exitCode: number) => void;
	onTransport?: (kind: 'ws' | 'sse' | 'disconnected') => void;
}

export interface PtyConnection {
	sendInput: (data: string) => void;
	resize: (rows: number, cols: number) => void;
	markSeen: () => void;
	close: () => void;
}

export function connectSessionPty(
	api: ApiClient,
	sessionId: string,
	callbacks: PtyCallbacks
): PtyConnection {
	let disposed = false;
	let ws: WebSocket | null = null;
	let sse: EventSource | null = null;
	let fallbackStarted = false;
	let openedWs = false;

	const startSseFallback = () => {
		if (disposed || fallbackStarted || typeof EventSource === 'undefined') return;
		fallbackStarted = true;
		sse = new EventSource(api.sessionStreamUrl(sessionId));
		sse.onopen = () => callbacks.onTransport?.('sse');
		sse.onmessage = (evt) => {
			try {
				const parsed = JSON.parse(evt.data) as { data?: string };
				if (typeof parsed.data === 'string') callbacks.onData(parsed.data);
			} catch {
				callbacks.onData(evt.data);
			}
		};
		sse.addEventListener('output', (evt) => {
			const raw = (evt as MessageEvent<string>).data;
			try {
				const parsed = JSON.parse(raw) as { data?: string };
				callbacks.onData(typeof parsed.data === 'string' ? parsed.data : raw);
			} catch {
				callbacks.onData(raw);
			}
		});
		sse.addEventListener('exit', (evt) => {
			const raw = (evt as MessageEvent<string>).data;
			try {
				const parsed = JSON.parse(raw) as { exit_code?: number };
				callbacks.onExit?.(parsed.exit_code ?? 0);
			} catch {
				callbacks.onExit?.(0);
			}
		});
		sse.onerror = () => callbacks.onTransport?.('disconnected');
	};

	if (typeof WebSocket !== 'undefined') {
		try {
			ws = new WebSocket(api.sessionWsUrl(sessionId));
			ws.binaryType = 'arraybuffer';
			ws.onopen = () => {
				openedWs = true;
				callbacks.onTransport?.('ws');
			};
			ws.onmessage = (evt) => {
				if (evt.data instanceof ArrayBuffer) {
					callbacks.onData(new Uint8Array(evt.data));
					return;
				}
				if (typeof evt.data === 'string') {
					try {
						const msg = JSON.parse(evt.data) as {
							type?: string;
							session?: AgentSession;
							exit_code?: number;
							data?: string;
						};
						if (msg.type === 'state' && msg.session) {
							callbacks.onState?.(normalizeSession(msg.session));
							return;
						}
						if (msg.type === 'exit') {
							callbacks.onExit?.(msg.exit_code ?? 0);
							return;
						}
						if (typeof msg.data === 'string') {
							callbacks.onData(msg.data);
							return;
						}
					} catch {
						// Raw text terminal output
					}
					callbacks.onData(evt.data);
				}
			};
			ws.onerror = () => {
				if (!openedWs) startSseFallback();
			};
			ws.onclose = () => {
				if (!openedWs) {
					startSseFallback();
				} else if (!disposed) {
					callbacks.onTransport?.('disconnected');
				}
			};
		} catch {
			startSseFallback();
		}
	} else {
		startSseFallback();
	}

	return {
		sendInput(data: string) {
			if (ws && ws.readyState === WebSocket.OPEN) {
				ws.send(JSON.stringify({ type: 'input', data }));
				return;
			}
			void api.sendSessionInput(sessionId, data).catch(() => {});
		},
		resize(rows: number, cols: number) {
			if (rows <= 0 || cols <= 0) return;
			if (ws && ws.readyState === WebSocket.OPEN) {
				ws.send(JSON.stringify({ type: 'resize', rows, cols }));
				return;
			}
			void api.resizeSession(sessionId, rows, cols).catch(() => {});
		},
		markSeen() {
			if (ws && ws.readyState === WebSocket.OPEN) {
				ws.send(JSON.stringify({ type: 'seen' }));
				return;
			}
			void api.markSessionSeen(sessionId).catch(() => {});
		},
		close() {
			disposed = true;
			ws?.close();
			sse?.close();
		}
	};
}
