import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import PaneBanner from '$lib/components/PaneBanner.svelte';
import type { AgentSession, ProfileQuotaSummary, RouteCandidate } from '$lib/types';

const baseSession: AgentSession = {
	id: 'sess-1',
	profile: 'conta-a',
	agent_type: 'agy',
	command: 'agy',
	cwd: '/repo/app',
	status: 'running',
	exit_code: 0,
	pid: 42,
	created_at: '2026-12-24T10:00:00Z',
	started_at: '2026-12-24T10:00:00Z',
	rows: 24,
	cols: 80
};

const best: RouteCandidate = {
	profile: 'conta-b',
	score: 110,
	remaining_pct: 90,
	healthy: true
};

describe('PaneBanner', () => {
	it('renders failover CTA when quota is exhausted or <= 5%', async () => {
		const onfailover = vi.fn();
		const lowQuota: ProfileQuotaSummary = {
			profile: 'conta-a',
			known: true,
			fiveHourPct: 3,
			weeklyPct: 50,
			effectivePct: 3,
			reset5h: null,
			resetWeekly: null,
			exhausted: false,
			low: true
		};

		render(PaneBanner, {
			props: { session: baseSession, quota: lowQuota, bestCandidate: best, onfailover }
		});

		expect(screen.getByRole('alert')).toHaveTextContent('Cota crítica (3%)');
		const btn = screen.getByRole('button', { name: /Continuar na Conta conta-b/i });
		await fireEvent.click(btn);
		expect(onfailover).toHaveBeenCalledWith('sess-1');
	});

	it('renders blocked alert message when attention_state is blocked', () => {
		render(PaneBanner, {
			props: {
				session: { ...baseSession, attention_state: 'blocked', attention_reason: 'Aprovar diff?' },
				bestCandidate: best,
				onfailover: vi.fn()
			}
		});
		expect(screen.getByRole('alert')).toHaveTextContent('Aprovar diff?');
	});

	it('stays hidden when session is healthy', () => {
		render(PaneBanner, {
			props: {
				session: baseSession,
				quota: {
					profile: 'conta-a',
					known: true,
					fiveHourPct: 80,
					weeklyPct: 75,
					effectivePct: 75,
					reset5h: null,
					resetWeekly: null,
					exhausted: false,
					low: false
				},
				bestCandidate: best,
				onfailover: vi.fn()
			}
		});
		expect(screen.queryByRole('alert')).not.toBeInTheDocument();
	});
});
