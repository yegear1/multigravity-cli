import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import DevLogsPanel from './DevLogsPanel.svelte';
import { FLEET_KEY, FleetState } from '$lib/state/fleet.svelte';
import type { DevLogQueryResponse } from '$lib/types';

function makeResponse(entries: DevLogQueryResponse['entries']): DevLogQueryResponse {
	return {
		entries,
		latest_id: entries.at(-1)?.id ?? 5,
		buffered: entries.length,
		capacity: 500,
		dropped: 0,
		totals: { error: 1, warn: 1, info: 0, debug: 0, trace: 0 }
	};
}

describe('DevLogsPanel', () => {
	it('loads logs, filters by level/source, and clears view with since_id cursor', async () => {
		const fleet = new FleetState();
		const spy = vi.spyOn(fleet.api, 'getDevLogs').mockResolvedValue({
			...makeResponse([
				{
					id: 5,
					ts_ms: 1735060000000,
					level: 'error',
					source: 'server',
					target: 'http',
					trace_id: 'req-55',
					repeat_count: 3,
					message: 'boom 500',
					fields: { status: '500' }
				}
			]),
			previous_crash: {
				file: 'servidor-anterior.log',
				lines: 1,
				content: 'panic: previous daemon crash'
			}
		});

		render(DevLogsPanel, {
			context: new Map([[FLEET_KEY, fleet]])
		});

		await waitFor(() => {
			expect(screen.getByText('boom 500')).toBeInTheDocument();
		});
		expect(spy).toHaveBeenCalledWith(expect.objectContaining({ level: 'warn', limit: 200 }));
		expect(screen.getByText('status=500')).toBeInTheDocument();
		expect(screen.getByText('x3')).toBeInTheDocument();
		expect(screen.getByText('req-55')).toBeInTheDocument();
		expect(screen.getByText(/servidor-anterior\.log/)).toBeInTheDocument();

		const sourceSelect = screen.getByLabelText('Filtrar por origem');
		await fireEvent.change(sourceSelect, { target: { value: 'desktop' } });
		await waitFor(() => {
			expect(spy).toHaveBeenCalledWith(expect.objectContaining({ source: 'desktop' }));
		});

		const clearBtn = screen.getByLabelText('Limpar visualização');
		await fireEvent.click(clearBtn);
		await waitFor(() => {
			expect(spy).toHaveBeenCalledWith(expect.objectContaining({ since_id: 5 }));
		});
	});
});
