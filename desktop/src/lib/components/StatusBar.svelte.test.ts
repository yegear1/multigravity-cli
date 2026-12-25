import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import StatusBar from '$lib/components/StatusBar.svelte';
import { FLEET_KEY, FleetState } from '$lib/state/fleet.svelte';

describe('StatusBar', () => {
	it('displays rolled-up attention count and switches stage modes', async () => {
		const fleet = new FleetState();
		fleet.sessions = [
			{
				id: 's1',
				profile: 'alpha',
				agent_type: 'agy',
				command: 'agy',
				cwd: '/repo/a',
				status: 'running',
				attention_state: 'blocked',
				ram_mb: 256,
				exit_code: 0,
				pid: 100,
				created_at: '2026-12-24T10:00:00Z',
				started_at: '2026-12-24T10:00:00Z',
				rows: 24,
				cols: 80
			}
		];

		render(StatusBar, {
			context: new Map([[FLEET_KEY, fleet]])
		});

		expect(screen.getByText('1 aguardando')).toBeInTheDocument();
		expect(screen.getByText('RAM 256 MB')).toBeInTheDocument();

		const gridTab = screen.getByRole('tab', { name: 'Grade' });
		await fireEvent.click(gridTab);
		expect(fleet.stageMode).toBe('grid');
		expect(gridTab).toHaveAttribute('aria-selected', 'true');
	});

	it('shows idle unauthenticated state instead of Tudo certo when no account is connected', () => {
		const fleet = new FleetState();
		fleet.profiles = [{ name: 'e2e-a', path: '/p/e2e-a', is_running: false, type: 'full' }];
		fleet.authStatuses = [{ profile: 'e2e-a', authenticated: false }];

		render(StatusBar, {
			context: new Map([[FLEET_KEY, fleet]])
		});

		expect(screen.getByText('Sem conta conectada')).toBeInTheDocument();
		expect(screen.queryByText('Tudo certo')).not.toBeInTheDocument();
	});
});
