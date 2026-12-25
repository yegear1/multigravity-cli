export type DevLogLevel = 'error' | 'warn' | 'info' | 'debug';

export interface DevLogEntry {
	level: DevLogLevel;
	source?: string;
	target: string;
	trace_id?: string;
	message: string;
	fields?: Record<string, string>;
}

const MAX_PENDING = 50;
const MAX_BATCH = 20;
const FLUSH_DELAY_MS = 250;
const MAX_MSG_CHARS = 512;
const MAX_STACK_CHARS = 480;

export interface DevLogReporterOptions {
	enabled?: boolean;
	endpoint?: string;
	token?: string;
	source?: string;
	fetchImpl?: typeof fetch;
	flushDelayMs?: number;
}

export interface ErrorBridgeOptions {
	captureConsoleError?: boolean;
}

function clip(value: string, max: number): string {
	return value.length > max ? value.slice(0, max) : value;
}

function extractCompactStack(stack: unknown): string | undefined {
	if (typeof stack !== 'string' || !stack.trim()) return undefined;
	const firstLines = stack
		.split('\n')
		.map((l) => l.trim())
		.filter(Boolean)
		.slice(0, 5)
		.join(' | ');
	return firstLines ? clip(firstLines, MAX_STACK_CHARS) : undefined;
}

export function formatErrorReason(reason: unknown): {
	message: string;
	traceId?: string;
	fields?: Record<string, string>;
} {
	if (reason instanceof Error) {
		const fields: Record<string, string> = {};
		if (reason.name) fields.name = clip(reason.name, 64);
		const stack = extractCompactStack(reason.stack);
		if (stack) fields.stack = stack;
		const maybeTrace = (reason as { traceId?: unknown }).traceId;
		const traceId =
			typeof maybeTrace === 'string' && maybeTrace.trim() ? maybeTrace.trim() : undefined;
		const maybeStatus = (reason as { status?: unknown }).status;
		if (typeof maybeStatus === 'number') fields.status = String(maybeStatus);
		return {
			message: clip(reason.message || reason.name || 'Error', MAX_MSG_CHARS),
			traceId,
			fields: Object.keys(fields).length > 0 ? fields : undefined
		};
	}
	if (typeof reason === 'string') {
		return { message: clip(reason, MAX_MSG_CHARS) };
	}
	try {
		return { message: clip(JSON.stringify(reason), MAX_MSG_CHARS) };
	} catch {
		return { message: clip(String(reason), MAX_MSG_CHARS) };
	}
}

function formatConsoleArgs(args: unknown[]): {
	message: string;
	traceId?: string;
	fields?: Record<string, string>;
} {
	const parts: string[] = [];
	let fields: Record<string, string> | undefined;
	let traceId: string | undefined;

	for (const arg of args) {
		if (arg instanceof Error) {
			const formatted = formatErrorReason(arg);
			parts.push(formatted.message);
			if (!fields && formatted.fields) fields = formatted.fields;
			if (!traceId && formatted.traceId) traceId = formatted.traceId;
		} else if (typeof arg === 'string') {
			parts.push(arg);
		} else {
			try {
				parts.push(JSON.stringify(arg));
			} catch {
				parts.push(String(arg));
			}
		}
	}

	return {
		message: clip(parts.join(' ').trim(), MAX_MSG_CHARS),
		traceId,
		fields
	};
}

export class DevLogReporter {
	private enabled: boolean;
	private endpoint: string;
	private token: string;
	private source: string;
	private fetchImpl: typeof fetch;
	private flushDelayMs: number;
	private pending: DevLogEntry[] = [];
	private timer: ReturnType<typeof setTimeout> | null = null;
	private flushing = false;
	private consecutiveFailures = 0;

	constructor(options: DevLogReporterOptions = {}) {
		this.enabled = options.enabled ?? true;
		this.endpoint = options.endpoint ?? '/api/v1/dev/logs';
		this.token = options.token ?? '';
		this.source = options.source ?? 'desktop';
		this.fetchImpl = options.fetchImpl ?? ((...args) => globalThis.fetch(...args));
		this.flushDelayMs = options.flushDelayMs ?? FLUSH_DELAY_MS;
	}

	configure(baseUrl: string, token = ''): void {
		const trimmed = baseUrl.replace(/\/+$/, '');
		this.endpoint = trimmed ? `${trimmed}/api/v1/dev/logs` : '/api/v1/dev/logs';
		this.token = token;
	}

	setEnabled(enabled: boolean): void {
		this.enabled = enabled;
		if (!enabled) {
			this.dispose();
		}
	}

	report(
		level: DevLogLevel,
		target: string,
		message: string,
		fields?: Record<string, string>,
		traceId?: string
	): void {
		if (!this.enabled) return;
		const cleanMsg = clip(String(message ?? '').trim(), MAX_MSG_CHARS);
		if (!cleanMsg) return;

		if (this.pending.length >= MAX_PENDING) {
			this.pending.shift();
		}
		const entry: DevLogEntry = {
			level,
			source: this.source,
			target: clip(target || this.source, 96),
			message: cleanMsg,
			fields
		};
		if (traceId && traceId.trim()) {
			entry.trace_id = clip(traceId.trim(), 64);
		}
		this.pending.push(entry);
		this.scheduleFlush();
	}

	private scheduleFlush(): void {
		if (this.timer || this.flushing) return;
		const backoffMultiplier =
			this.consecutiveFailures > 0 ? Math.min(4, 1 << this.consecutiveFailures) : 1;
		this.timer = setTimeout(() => {
			this.timer = null;
			void this.flush();
		}, this.flushDelayMs * backoffMultiplier);
	}

	async flush(): Promise<void> {
		if (!this.enabled || this.flushing || this.pending.length === 0) return;
		this.flushing = true;
		const batch = this.pending.splice(0, MAX_BATCH);
		try {
			const headers: Record<string, string> = { 'content-type': 'application/json' };
			if (this.token) headers.Authorization = `Bearer ${this.token}`;
			const res = await this.fetchImpl(this.endpoint, {
				method: 'POST',
				headers,
				body: JSON.stringify({ entries: batch }),
				keepalive: true
			});
			if (res && !res.ok && res.status >= 500) {
				throw new Error(`HTTP ${res.status}`);
			}
			this.consecutiveFailures = 0;
		} catch {
			// Re-queue once on transient daemon restart while keeping bounded pending capacity
			// and never triggering recursive error reporting.
			this.consecutiveFailures++;
			if (this.consecutiveFailures === 1 && this.enabled) {
				const room = Math.max(0, MAX_PENDING - this.pending.length);
				if (room > 0) {
					this.pending.unshift(...batch.slice(-room));
				}
			}
		} finally {
			this.flushing = false;
			if (this.pending.length > 0 && this.consecutiveFailures < 3) {
				this.scheduleFlush();
			}
		}
	}

	dispose(): void {
		if (this.timer) {
			clearTimeout(this.timer);
			this.timer = null;
		}
		this.pending = [];
		this.consecutiveFailures = 0;
	}
}

export const defaultDevLogReporter = new DevLogReporter({ enabled: false });
let installed = false;

export function reportDevLog(
	level: DevLogLevel,
	target: string,
	message: string,
	fields?: Record<string, string>,
	traceId?: string
): void {
	defaultDevLogReporter.report(level, target, message, fields, traceId);
}

/**
 * Installs window-level error, unhandledrejection, and optional console.error hooks
 * forwarding sanitized diagnostics to the daemon ring buffer.
 * Returns a cleanup callback for component/state teardown.
 */
export function installErrorBridge(
	reporter: DevLogReporter = defaultDevLogReporter,
	options: ErrorBridgeOptions = {}
): () => void {
	if (typeof window === 'undefined' || installed) {
		return () => {};
	}
	installed = true;
	const captureConsole = options.captureConsoleError ?? true;

	const onError = (event: ErrorEvent) => {
		const target = event.filename ? 'window:error' : 'window:resource';
		const message = event.message || event.error?.message || 'Unhandled browser error';
		const fields: Record<string, string> = {};
		if (event.filename) fields.file = clip(event.filename, 160);
		if (event.lineno) fields.line = String(event.lineno);
		if (event.colno) fields.col = String(event.colno);
		const stack = extractCompactStack(event.error?.stack);
		if (stack) fields.stack = stack;
		const maybeTrace = (event.error as { traceId?: unknown } | undefined)?.traceId;
		const traceId = typeof maybeTrace === 'string' ? maybeTrace : undefined;
		reporter.report(event.error ? 'error' : 'warn', target, message, fields, traceId);
	};

	const onUnhandledRejection = (event: PromiseRejectionEvent) => {
		const { message, traceId, fields } = formatErrorReason(event.reason);
		reporter.report('error', 'window:unhandledrejection', message, fields, traceId);
	};

	window.addEventListener('error', onError);
	window.addEventListener('unhandledrejection', onUnhandledRejection);

	const origConsoleError = captureConsole ? console.error : null;
	let inConsoleError = false;
	if (origConsoleError) {
		console.error = (...args: unknown[]) => {
			if (!inConsoleError) {
				inConsoleError = true;
				try {
					const { message, traceId, fields } = formatConsoleArgs(args);
					if (message) {
						reporter.report('error', 'console:error', message, fields, traceId);
					}
				} finally {
					inConsoleError = false;
				}
			}
			origConsoleError.apply(console, args);
		};
	}

	return () => {
		window.removeEventListener('error', onError);
		window.removeEventListener('unhandledrejection', onUnhandledRejection);
		if (origConsoleError) {
			console.error = origConsoleError;
		}
		reporter.dispose();
		installed = false;
	};
}
