import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import DashboardView from '$lib/components/DashboardView.svelte';
import { buildQuotaMap } from '$lib/state/fleet';

describe('DashboardView', () => {
	it('renders KPI strip, open hubs, and session/account cards with actions', async () => {
		const onfocussession = vi.fn();
		const onfailover = vi.fn();
		const onlaunchide = vi.fn();
		const onnewsession = vi.fn();
		const onopenhub = vi.fn();
		const onfocushub = vi.fn();
		const onfailoverhub = vi.fn();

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
				hubs: [
					{
						profile: 'alpha',
						url: 'http://127.0.0.1:4100',
						embed_url: 'http://127.0.0.1:4101',
						port: 4100,
						embed_port: 4101,
						pid: 555,
						cwd: '/repo/deck',
						started_at: '2026-12-24T12:00:00Z',
						ram_mb: 256,
						cpu_pct: 12
					}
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
				totalRamMb: 768,
				quotaHistory: {
					profiles: [
						{
							profile: 'alpha',
							samples: [],
							summary: {
								samples: 5,
								prompt_tokens: 9000,
								completion_tokens: 3500,
								total_tokens: 12500
							}
						}
					],
					summary: {
						samples: 5,
						prompt_tokens: 9000,
						completion_tokens: 3500,
						total_tokens: 12500
					}
				},
				statsReport: {
					profiles: [
						{ name: '.multigravity', size: '4K', extension_count: 0 },
						{ name: 'alpha', size: '800 MB', extension_count: 4 },
						{ name: 'beta', size: '600 MB', extension_count: 2 }
					],
					total_size: '1.4 GB'
				},
				onnewsession,
				onfocussession,
				onfailover,
				onlaunchide,
				onopenhub,
				onfocushub,
				onfailoverhub
			}
		});

		expect(screen.getByText('1/2')).toBeInTheDocument();
		expect(screen.getByText('62%')).toBeInTheDocument();
		expect(screen.getByText('768 MB')).toBeInTheDocument();
		expect(screen.getByText('Instâncias Antigravity Abertas (1)')).toBeInTheDocument();
		expect(screen.getByText(/:4100 · deck · 256 MB · 12%/)).toBeInTheDocument();
		expect(screen.getByText('Uso & Armazenamento')).toBeInTheDocument();
		expect(screen.getAllByText('12.5k')).toHaveLength(2);
		expect(screen.getByText('9.0k in · 3.5k out')).toBeInTheDocument();
		expect(screen.getByText('1.4 GB')).toBeInTheDocument();
		expect(screen.getByText('800 MB')).toBeInTheDocument();
		expect(screen.getByText('4 ext')).toBeInTheDocument();
		expect(screen.queryByText('.multigravity')).not.toBeInTheDocument();

		const root = screen
			.getByRole('heading', { name: 'Painel de Comando' })
			.closest('.\\@container');
		expect(root).not.toBeNull();
		expect(root?.querySelector('.\\@sm\\:grid-cols-2.\\@2xl\\:grid-cols-4')).not.toBeNull();
		expect(root?.querySelector('.lg\\:grid-cols-4')).toBeNull();

		const focusButtons = screen.getAllByRole('button', { name: 'Focar' });
		await fireEvent.click(focusButtons[0]);
		expect(onfocushub).toHaveBeenCalledWith('alpha');

		await fireEvent.click(screen.getByRole('button', { name: 'Trocar Conta' }));
		expect(onfailoverhub).toHaveBeenCalledWith('alpha', '/repo/deck');

		await fireEvent.click(focusButtons[1]);
		expect(onfocussession).toHaveBeenCalledWith('s1');

		await fireEvent.click(screen.getByRole('button', { name: 'Trocar' }));
		expect(onfailover).toHaveBeenCalledWith('s1');

		await fireEvent.click(screen.getByRole('button', { name: 'Abrir Antigravity' }));
		expect(onopenhub).toHaveBeenCalledWith('');

		await fireEvent.click(screen.getByRole('button', { name: /\+ Terminal CLI/i }));
		expect(onnewsession).toHaveBeenCalledWith('');

		const openButtons = screen.getAllByRole('button', { name: 'Abrir na tela' });
		await fireEvent.click(openButtons[0]);
		expect(onopenhub).toHaveBeenCalledWith('alpha');

		const ideButtons = screen.getAllByRole('button', { name: 'IDE' });
		await fireEvent.click(ideButtons[1]);
		expect(onlaunchide).toHaveBeenCalledWith('beta');
	});
});
