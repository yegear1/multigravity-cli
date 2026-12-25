import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import NewProfileDialog from './NewProfileDialog.svelte';
import { FLEET_KEY, FleetState } from '$lib/state/fleet.svelte';

describe('NewProfileDialog', () => {
	it('renders bits-ui switches styled by controls.css and submits toggled state', async () => {
		const fleet = new FleetState();
		fleet.newProfileOpen = true;
		const createSpy = vi.spyOn(fleet, 'createProfile').mockResolvedValue();

		render(NewProfileDialog, {
			context: new Map([[FLEET_KEY, fleet]])
		});

		const authOnlySwitch = await screen.findByRole('switch', { name: 'Modo auth-only' });
		const loginNowSwitch = screen.getByRole('switch', { name: 'Iniciar login OAuth agora' });

		expect(authOnlySwitch.tagName).toBe('BUTTON');
		expect(authOnlySwitch).toHaveClass('switch');
		expect(authOnlySwitch).toHaveAttribute('data-state', 'checked');
		expect(authOnlySwitch).toHaveAttribute('aria-checked', 'true');

		expect(loginNowSwitch.tagName).toBe('BUTTON');
		expect(loginNowSwitch).toHaveClass('switch');
		expect(loginNowSwitch).toHaveAttribute('data-state', 'checked');

		const controlsCss = readFileSync(resolve(process.cwd(), 'src/styles/controls.css'), 'utf8');
		expect(controlsCss).toContain('button[role="switch"].switch');
		expect(controlsCss).toContain('button[role="switch"].switch[data-state="checked"]');
		expect(controlsCss).toContain('button[role="switch"].switch[aria-checked="true"]');
		expect(controlsCss).toContain('button[role="switch"].switch[data-disabled]');
		expect(controlsCss).toContain('pointer-events: none;');

		await fireEvent.click(loginNowSwitch);
		expect(loginNowSwitch).toHaveAttribute('data-state', 'unchecked');
		expect(loginNowSwitch).toHaveAttribute('aria-checked', 'false');

		const nameInput = screen.getByLabelText('Nome do perfil');
		await fireEvent.input(nameInput, { target: { value: 'e2e-ui-temp' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Criar perfil' }));

		await waitFor(() => {
			expect(createSpy).toHaveBeenCalledWith('e2e-ui-temp', true, false);
		});
	});
});
