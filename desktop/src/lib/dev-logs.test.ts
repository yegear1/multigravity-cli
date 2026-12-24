import { afterEach, describe, expect, it, vi } from 'vitest';
import { DevLogReporter, installErrorBridge } from './dev-logs';

describe('DevLogReporter', () => {
	afterEach(() => {
		vi.useRealTimers();
	});

	it('batches reports and sends Authorization header when token is configured', async () => {
		const fetchMock = vi.fn().mockResolvedValue(new Response('{}', { status: 200 }));
		const reporter = new DevLogReporter({
			enabled: true,
			fetchImpl: fetchMock,
			flushDelayMs: 5000
		});
		reporter.configure('http://127.0.0.1:8989/', 'tok-123');

		reporter.report('error', 'ui:pane', 'boom', { session: 's1' });
		reporter.report('warn', 'sse', 'reconnecting');
		reporter.report('info', 'ignored', '   ');

		await reporter.flush();

		expect(fetchMock).toHaveBeenCalledTimes(1);
		const [url, init] = fetchMock.mock.calls[0];
		expect(url).toBe('http://127.0.0.1:8989/api/v1/dev/logs');
		expect((init?.headers as Record<string, string>).Authorization).toBe('Bearer tok-123');

		const body = JSON.parse(String(init?.body));
		expect(body.entries).toHaveLength(2);
		expect(body.entries[0]).toMatchObject({
			level: 'error',
			source: 'desktop',
			target: 'ui:pane',
			message: 'boom',
			fields: { session: 's1' }
		});
		reporter.dispose();
	});

	it('evicts oldest entries beyond max pending and swallows network failures', async () => {
		const fetchMock = vi.fn().mockRejectedValue(new Error('network down'));
		const reporter = new DevLogReporter({
			enabled: true,
			fetchImpl: fetchMock,
			flushDelayMs: 5000
		});

		for (let i = 0; i < 60; i++) {
			reporter.report('error', 't', `msg-${i}`);
		}

		await expect(reporter.flush()).resolves.toBeUndefined();
		const body = JSON.parse(String(fetchMock.mock.calls[0][1]?.body));
		expect(body.entries).toHaveLength(20);
		expect(body.entries[0].message).toBe('msg-10');
		reporter.dispose();
	});

	it('captures window error events and cleans up listener', async () => {
		const fetchMock = vi.fn().mockResolvedValue(new Response('{}', { status: 200 }));
		const reporter = new DevLogReporter({
			enabled: true,
			fetchImpl: fetchMock,
			flushDelayMs: 5000
		});
		const cleanup = installErrorBridge(reporter);

		window.dispatchEvent(
			new ErrorEvent('error', {
				message: 'script exploded',
				filename: 'app.ts',
				lineno: 12,
				colno: 4,
				error: new Error('script exploded')
			})
		);
		await reporter.flush();

		expect(fetchMock).toHaveBeenCalledTimes(1);
		const body = JSON.parse(String(fetchMock.mock.calls[0][1]?.body));
		expect(body.entries[0]).toMatchObject({
			level: 'error',
			target: 'window:error',
			message: 'script exploded',
			fields: { file: 'app.ts', line: '12', col: '4' }
		});

		cleanup();
		window.dispatchEvent(new ErrorEvent('error', { message: 'after cleanup' }));
		await reporter.flush();
		expect(fetchMock).toHaveBeenCalledTimes(1);
	});
});
