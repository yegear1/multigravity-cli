import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import DashboardView from '$lib/components/DashboardView.svelte';
import { buildQuotaMap } from '$lib/state/fleet';

describe('DashboardView', () => {
	it('renders KPI strip and session/account cards with actions', async () => {
		const onfocussession = vi.fn();
		const onfailover = vi.fn();
		const onlaunchide = vi.fn();
		const onnewsession = vi.fn();

		const quotaMap = buildQuotaMap([
			{ profile: 'alpha', five_hour_pct: 84, weekly_pct: 70 },
			{ profile: 'beta', five_hour_pct: 40, weekly_pct: 55 }
		]);

		render(DashboardView, {
			props: {
				profiles: [
					{ name: 'alpha', path: '/p/alpha', is_running: true, type: 'auth-only' },
					{ name: 'beta', path: '/p/beta', is_running: false, type: 'full' }
				],
				sessions: [
					{
						id: 's1',
						profile: 'alpha',
						agent_type: 'agy',
						command: 'agy',
						cwd: '/repo/deck',
						label: 'deck-ui',
						status: 'running',
						ram_mb: 512,
						exit_code: 0,
						pid: 999,
						created_at: '2026-12-24T10:00:00Z',
						started_at: '2026-12-24T10:00:00Z',
						rows: 24,
						cols: 80
					}
				],
				quotaMap,
				activeProfileCount: 1,
				attentionCount: 2,
				poolQuotaAvg: 62,
				totalRamMb: 512,
				onnewsession,
				onfocussession,
				onfailover,
				onlaunchide
			}
		});

		expect(screen.getByText('1/2')).toBeInTheDocument();
		expect(screen.getByText('62%')).toBeInTheDocument();
		expect(screen.getByText('512 MB')).toBeInTheDocument();

		await fireEvent.click(screen.getByRole('button', { name: 'Focar' }));
		expect(onfocussession).toHaveBeenCalledWith('s1');

		await fireEvent.click(screen.getByRole('button', { name: 'Trocar' }));
		expect(onfailover).toHaveBeenCalledWith('s1');

		await fireEvent.click(screen.getByRole('button', { name: /Nova sessão agy/i }));
		expect(onnewsession).toHaveBeenCalledWith('');
	});
});
