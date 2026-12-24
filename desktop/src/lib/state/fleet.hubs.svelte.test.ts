import { describe, expect, it, vi } from 'vitest';
import { FleetState } from '$lib/state/fleet.svelte';
import type { HubInstance } from '$lib/types';

function makeHub(profile: string, port: number, cwd?: string): HubInstance {
	return {
		profile,
		url: `http://127.0.0.1:${port}`,
		embed_url: `http://127.0.0.1:${port + 1}`,
		port,
		embed_port: port + 1,
		pid: port,
		cwd,
		started_at: '2026-12-24T12:00:00Z'
	};
}

describe('FleetState hubs lifecycle', () => {
	it('opens embedded Antigravity GUI, switches stageMode to focus/grid, and closes cleanly', async () => {
		const fleet = new FleetState();
		const hubA = makeHub('acct-a', 4100, '/repo/app');
		const hubB = makeHub('acct-b', 4200, '/repo/app');

		vi.spyOn(fleet.api, 'openProfileHub').mockResolvedValueOnce(hubA).mockResolvedValueOnce(hubB);
		vi.spyOn(fleet.api, 'stopProfileHub').mockResolvedValue({ profile: 'acct-a', stopped: true });

		await fleet.openAntigravityGui('acct-a', '/repo/app');
		expect(fleet.hubs).toEqual([hubA]);
		expect(fleet.activeHubProfile).toBe('acct-a');
		expect(fleet.stageKind).toBe('hub');
		expect(fleet.stageMode).toBe('focus');

		fleet.setStageMode('dashboard');
		await fleet.openAntigravityGui('acct-b', '/repo/app');
		expect(fleet.hubs).toHaveLength(2);
		expect(fleet.activeHubProfile).toBe('acct-b');
		expect(fleet.stageMode).toBe('grid');

		await fleet.switchHubAccount('acct-b', 'acct-a', undefined, false);
		expect(fleet.activeHubProfile).toBe('acct-a');
		expect(fleet.hubs).toHaveLength(2);

		await fleet.closeAntigravityGui('acct-a');
		expect(fleet.hubs).toEqual([hubB]);
		expect(fleet.activeHubProfile).toBe('acct-b');
	});
});
