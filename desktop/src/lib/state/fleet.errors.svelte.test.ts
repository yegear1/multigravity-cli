import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '$lib/api/client';
import { defaultDevLogReporter } from '$lib/dev-logs';
import { FleetState } from './fleet.svelte';

describe('FleetState error reporting', () => {
	afterEach(() => {
		vi.restoreAllMocks();
	});

	it('forwards toast.error actions with traceId, status, and context fields to dev logs', async () => {
		const fleet = new FleetState();
		const reportSpy = vi.spyOn(defaultDevLogReporter, 'report').mockImplementation(() => {});
		vi.spyOn(fleet.api, 'launchProfile').mockRejectedValue(
			new ApiError('profile locked', 409, 'trace-launch-1')
		);

		await fleet.launchIde('alpha');

		expect(reportSpy).toHaveBeenCalledWith(
			'error',
			'fleet:launchIde',
			'Erro ao abrir IDE: profile locked',
			expect.objectContaining({
				name: 'ApiError',
				status: '409',
				profile: 'alpha'
			}),
			'trace-launch-1'
		);
	});

	it('forwards non-HTTP validation errors when no account is available', async () => {
		const fleet = new FleetState();
		const reportSpy = vi.spyOn(defaultDevLogReporter, 'report').mockImplementation(() => {});

		const res = await fleet.openAntigravityGui('');

		expect(res).toBeNull();
		expect(reportSpy).toHaveBeenCalledWith(
			'error',
			'fleet:openAntigravityGui',
			'Nenhuma conta disponível: Crie e autentique uma conta primeiro.',
			undefined,
			undefined
		);
	});
});
