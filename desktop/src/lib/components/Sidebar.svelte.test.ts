import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import Sidebar from './Sidebar.svelte';
import { FLEET_KEY, FleetState } from '$lib/state/fleet.svelte';

describe('Sidebar', () => {
	it('renders Eco Mode bits-ui switch and toggles it on click', async () => {
		const fleet = new FleetState();
		const ecoSpy = vi.spyOn(fleet, 'setEcoMode');

		render(Sidebar, {
			context: new Map([[FLEET_KEY, fleet]])
		});

		const ecoSwitch = screen.getByRole('switch', { name: 'Alternar Eco Mode' });
		expect(ecoSwitch.tagName).toBe('BUTTON');
		expect(ecoSwitch).toHaveClass('switch');
		expect(ecoSwitch).toHaveAttribute('data-state', fleet.ecoMode ? 'checked' : 'unchecked');

		const nextExpected = !fleet.ecoMode;
		await fireEvent.click(ecoSwitch);

		expect(ecoSpy).toHaveBeenCalledWith(nextExpected);
		expect(ecoSwitch).toHaveAttribute('data-state', nextExpected ? 'checked' : 'unchecked');
		expect(ecoSwitch).toHaveAttribute('aria-checked', String(nextExpected));
	});

	it('shows compact tokens and disk size on account rows when available', () => {
		const fleet = new FleetState();
		fleet.profiles = [
			{ name: 'alpha', path: '/p/alpha', is_running: false, type: 'full' },
			{ name: 'beta', path: '/p/beta', is_running: false, type: 'auth-only' }
		];
		fleet.statsReport = {
			profiles: [
				{ name: 'alpha', size: '420 MB', extension_count: 3 },
				{ name: 'beta', size: '18 MB', extension_count: 0 }
			],
			total_size: '438 MB'
		};
		fleet.quotaHistory = {
			profiles: [
				{
					profile: 'alpha',
					samples: [],
					summary: { samples: 2, prompt_tokens: 9000, completion_tokens: 3500, total_tokens: 12500 }
				}
			],
			summary: { samples: 2, prompt_tokens: 9000, completion_tokens: 3500, total_tokens: 12500 }
		};

		render(Sidebar, {
			context: new Map([[FLEET_KEY, fleet]])
		});

		expect(screen.getByText('12.5k tok')).toBeInTheDocument();
		expect(screen.getByText('420 MB')).toBeInTheDocument();
		expect(screen.getByText('— tok')).toBeInTheDocument();
		expect(screen.getByText('18 MB')).toBeInTheDocument();
	});
});
