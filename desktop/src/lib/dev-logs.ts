export type DevLogLevel = 'error' | 'warn' | 'info' | 'debug';

export interface DevLogEntry {
	level: DevLogLevel;
	source?: string;
	target: string;
	message: string;
	fields?: Record<string, string>;
}

const MAX_PENDING = 50;
const MAX_BATCH = 20;
const FLUSH_DELAY_MS = 250;
const MAX_MSG_CHARS = 512;

export interface DevLogReporterOptions {
	enabled?: boolean;
	endpoint?: string;
	token?: string;
	source?: string;
	fetchImpl?: typeof fetch;
	flushDelayMs?: number;
}

function clip(value: string, max: number): string {
	return value.length > max ? value.slice(0, max) : value;
}

function formatErrorReason(reason: unknown): { message: string; fields?: Record<string, string> } {
	if (reason instanceof Error) {
		const fields: Record<string, string> = {};
		if (reason.name) fields.name = clip(reason.name, 64);
		if (reason.stack) {
			const firstLines = reason.stack.split('\n').slice(0, 4).join(' | ');
			fields.stack = clip(firstLines, 240);
		}
		return {
			message: clip(reason.message || reason.name || 'Error', MAX_MSG_CHARS),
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
		fields?: Record<string, string>
	): void {
		if (!this.enabled) return;
		const cleanMsg = clip(String(message ?? '').trim(), MAX_MSG_CHARS);
		if (!cleanMsg) return;

		if (this.pending.length >= MAX_PENDING) {
			this.pending.shift();
		}
		this.pending.push({
			level,
			source: this.source,
			target: clip(target || this.source, 96),
			message: cleanMsg,
			fields
		});
		this.scheduleFlush();
	}

	private scheduleFlush(): void {
		if (this.timer || this.flushing) return;
		this.timer = setTimeout(() => {
			this.timer = null;
			void this.flush();
		}, this.flushDelayMs);
	}

	async flush(): Promise<void> {
		if (!this.enabled || this.flushing || this.pending.length === 0) return;
		this.flushing = true;
		const batch = this.pending.splice(0, MAX_BATCH);
		try {
			const headers: Record<string, string> = { 'content-type': 'application/json' };
			if (this.token) headers.Authorization = `Bearer ${this.token}`;
			await this.fetchImpl(this.endpoint, {
				method: 'POST',
				headers,
				body: JSON.stringify({ entries: batch }),
				keepalive: true
			});
		} catch {
			// Never trigger recursive error reporting when the daemon is down or unreachable.
		} finally {
			this.flushing = false;
			if (this.pending.length > 0) this.scheduleFlush();
		}
	}

	dispose(): void {
		if (this.timer) {
			clearTimeout(this.timer);
			this.timer = null;
		}
		this.pending = [];
	}
}

export const defaultDevLogReporter = new DevLogReporter({ enabled: false });
let installed = false;

export function reportDevLog(
	level: DevLogLevel,
	target: string,
	message: string,
	fields?: Record<string, string>
): void {
	defaultDevLogReporter.report(level, target, message, fields);
}

/**
 * Installs window-level error and unhandledrejection hooks forwarding to the daemon ring buffer.
 * Returns a cleanup callback for component/state teardown.
 */
export function installErrorBridge(reporter: DevLogReporter = defaultDevLogReporter): () => void {
	if (typeof window === 'undefined' || installed) {
		return () => {};
	}
	installed = true;

	const onError = (event: ErrorEvent) => {
		const target = event.filename ? 'window:error' : 'window:resource';
		const message = event.message || event.error?.message || 'Unhandled browser error';
		const fields: Record<string, string> = {};
		if (event.filename) fields.file = clip(event.filename, 160);
		if (event.lineno) fields.line = String(event.lineno);
		if (event.colno) fields.col = String(event.colno);
		reporter.report(event.error ? 'error' : 'warn', target, message, fields);
	};

	const onUnhandledRejection = (event: PromiseRejectionEvent) => {
		const { message, fields } = formatErrorReason(event.reason);
		reporter.report('error', 'window:unhandledrejection', message, fields);
	};

	window.addEventListener('error', onError);
	window.addEventListener('unhandledrejection', onUnhandledRejection);

	return () => {
		window.removeEventListener('error', onError);
		window.removeEventListener('unhandledrejection', onUnhandledRejection);
		reporter.dispose();
		installed = false;
	};
}
