import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import AgyHubPane from '$lib/components/AgyHubPane.svelte';
import { FLEET_KEY, FleetState } from '$lib/state/fleet.svelte';
import type { HubInstance } from '$lib/types';

const sampleHub: HubInstance = {
	profile: 'work-pro',
	url: 'http://127.0.0.1:4100',
	embed_url: 'http://127.0.0.1:4101',
	port: 4100,
	embed_port: 4101,
	pid: 4242,
	cwd: '/repo/deck',
	started_at: '2026-12-24T12:00:00Z'
};

describe('AgyHubPane', () => {
	it('renders embedded iframe using embed_url and supports instant hidden toggle', () => {
		const fleet = new FleetState();
		fleet.profiles = [
			{ name: 'work-pro', path: '/p/work-pro', is_running: true, type: 'auth-only' }
		];
		fleet.quotas = [{ profile: 'work-pro', five_hour_pct: 80, weekly_pct: 65 }];

		const { container } = render(AgyHubPane, {
			props: { hub: sampleHub, hidden: true },
			context: new Map([[FLEET_KEY, fleet]])
		});

		const iframe = screen.getByTitle('Antigravity — work-pro');
		expect(iframe).toHaveAttribute('src', 'http://127.0.0.1:4101');
		expect(iframe).toHaveAttribute('allow', 'clipboard-read; clipboard-write');
		const region = container.querySelector('section[aria-label="Antigravity work-pro"]');
		expect(region).not.toBeNull();
		expect(region).toHaveAttribute('hidden');
		expect(region).toHaveClass('hidden');
	});

	it('shows quota banner with 1-click switch to best healthy candidate', async () => {
		const fleet = new FleetState();
		fleet.profiles = [
			{ name: 'work-pro', path: '/p/work-pro', is_running: true, type: 'auth-only' },
			{ name: 'backup-hi', path: '/p/backup-hi', is_running: true, type: 'auth-only' }
		];
		fleet.quotas = [
			{ profile: 'work-pro', five_hour_pct: 0, weekly_pct: 10 },
			{ profile: 'backup-hi', five_hour_pct: 92, weekly_pct: 88 }
		];
		fleet.hubs = [sampleHub];
		const switchSpy = vi.spyOn(fleet, 'switchHubAccount').mockResolvedValue();

		render(AgyHubPane, {
			props: { hub: sampleHub },
			context: new Map([[FLEET_KEY, fleet]])
		});

		expect(screen.getByRole('alert')).toHaveTextContent('Cota esgotada em work-pro.');
		const switchBtn = screen.getByRole('button', { name: /Continuar na Conta backup-hi/i });
		await fireEvent.click(switchBtn);
		expect(switchSpy).toHaveBeenCalledWith('work-pro', 'backup-hi', '/repo/deck');
	});
});
