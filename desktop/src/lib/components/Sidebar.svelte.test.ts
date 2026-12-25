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
});
