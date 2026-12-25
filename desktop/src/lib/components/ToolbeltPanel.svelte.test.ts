import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import ToolbeltPanel from './ToolbeltPanel.svelte';
import { FLEET_KEY, FleetState } from '$lib/state/fleet.svelte';
import type { ProfileToolbelt } from '$lib/types';

function makeToolbelt(overrides: Partial<ProfileToolbelt> = {}): ProfileToolbelt {
	return {
		profile: 'alpha',
		mcp_mode: 'shared',
		skills_mode: 'shared',
		disabled_mcp: [],
		disabled_skills: [],
		disabled_plugins: [],
		servers: [
			{
				id: 'github',
				name: 'github',
				source: 'host',
				transport: 'stdio',
				command: 'npx',
				status: 'ok'
			}
		],
		skills: [
			{
				id: 'demo-folder',
				name: 'demo-skill',
				source: 'host',
				description: 'Skill de teste',
				path: '/tmp/skills/demo-folder',
				status: 'ok'
			}
		],
		plugins: [
			{
				id: 'plug-a',
				name: 'Plugin A',
				source: 'host',
				path: '/tmp/plugins/plug-a',
				status: 'ok'
			}
		],
		checks: [
			{
				name: 'host MCP config',
				status: 'warning',
				message: 'host MCP config: empty file'
			}
		],
		errors: 0,
		warnings: 1,
		healthy: true,
		...overrides
	};
}

describe('ToolbeltPanel', () => {
	it('loads profile toolbelt, toggles skill and MCP items, and switches sharing mode', async () => {
		const fleet = new FleetState();
		fleet.profiles = [{ name: 'alpha', path: '/p/alpha', is_running: false, type: 'full' }];
		fleet.selectedProfileName = 'alpha';

		const getSpy = vi.spyOn(fleet.api, 'getProfileToolbelt').mockResolvedValue(makeToolbelt());
		const setSpy = vi
			.spyOn(fleet.api, 'setToolbeltItem')
			.mockImplementation(async (_profile, kind, name, enabled) => {
				if (kind === 'skills') {
					return makeToolbelt({
						disabled_skills: enabled ? [] : [name],
						skills: [
							{
								id: 'demo-folder',
								name: 'demo-skill',
								source: 'host',
								description: 'Skill de teste',
								path: '/tmp/skills/demo-folder',
								status: 'ok',
								disabled: !enabled
							}
						]
					});
				}
				return makeToolbelt({
					disabled_mcp: enabled ? [] : [name],
					servers: [
						{
							id: 'github',
							name: 'github',
							source: 'host',
							transport: 'stdio',
							command: 'npx',
							status: 'ok',
							disabled: !enabled
						}
					]
				});
			});
		const shareSpy = vi.spyOn(fleet.api, 'setResourceSharing').mockResolvedValue({});

		render(ToolbeltPanel, {
			context: new Map([[FLEET_KEY, fleet]])
		});

		await waitFor(() => {
			expect(screen.getByText('demo-skill')).toBeInTheDocument();
		});
		expect(getSpy).toHaveBeenCalledWith('alpha');
		expect(screen.getByText(/0 erro\(s\) · 1 aviso\(s\)/)).toBeInTheDocument();

		const skillSwitch = screen.getByRole('switch', { name: 'Desativar skill demo-skill' });
		await fireEvent.click(skillSwitch);
		await waitFor(() => {
			expect(setSpy).toHaveBeenCalledWith('alpha', 'skills', 'demo-folder', false);
		});
		expect(screen.getByRole('switch', { name: 'Ativar skill demo-skill' })).toHaveAttribute(
			'aria-checked',
			'false'
		);

		await fireEvent.click(screen.getByRole('tab', { name: /MCP/ }));
		const mcpSwitch = screen.getByRole('switch', { name: 'Desativar MCP github' });
		await fireEvent.click(mcpSwitch);
		await waitFor(() => {
			expect(setSpy).toHaveBeenCalledWith('alpha', 'mcp', 'github', false);
		});

		await fireEvent.click(screen.getByRole('button', { name: /MCP\s+compartilhado/i }));
		await waitFor(() => {
			expect(shareSpy).toHaveBeenCalledWith('alpha', 'mcp', 'toggle');
		});
	});

	it('disables item switches when category is isolated', async () => {
		const fleet = new FleetState();
		fleet.profiles = [{ name: 'beta', path: '/p/beta', is_running: false, type: 'full' }];
		fleet.selectedProfileName = 'beta';
		vi.spyOn(fleet.api, 'getProfileToolbelt').mockResolvedValue(
			makeToolbelt({ profile: 'beta', mcp_mode: 'isolated', skills_mode: 'isolated' })
		);

		render(ToolbeltPanel, {
			context: new Map([[FLEET_KEY, fleet]])
		});

		await waitFor(() => {
			expect(screen.getByText('demo-skill')).toBeInTheDocument();
		});
		expect(screen.getByRole('switch', { name: 'Desativar skill demo-skill' })).toBeDisabled();
	});
});
