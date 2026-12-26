import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import SwarmView from './SwarmView.svelte';
import { FLEET_KEY, FleetState } from '$lib/state/fleet.svelte';
import { SwarmState } from '$lib/state/swarm.svelte';
import type {
	SwarmApplyResult,
	SwarmDetailResponse,
	SwarmMetrics,
	SwarmSummary
} from '$lib/types';

function jsonResponse(body: unknown, status = 200): Response {
	return new Response(JSON.stringify(body), {
		status,
		headers: { 'Content-Type': 'application/json' }
	});
}

function makeMetrics(overrides: Partial<SwarmMetrics> = {}): SwarmMetrics {
	return {
		swarm_id: 'swarm-ui',
		total_turns: 2,
		completed_turns: 1,
		failed_turns: 1,
		failover_count: 1,
		total_tokens: 1500,
		cached_tokens: 600,
		used_tokens: 1500,
		wasted_tokens: 0,
		total_additions: 42,
		total_deletions: 7,
		first_pass_rate: 0.5,
		self_heal_rate: 1.0,
		cache_hit_rate: 0.4,
		value_retention_rate: null,
		members: [
			{
				name: 'worker-ui',
				profile: 'dev-b',
				model: 'gemini-2.5-pro',
				turns: 2,
				completed_turns: 1,
				failed_turns: 1,
				failovers: 1,
				tokens_used: 1500,
				cached_tokens: 600,
				additions: 42,
				deletions: 7,
				first_pass_rate: 0.0,
				cache_hit_rate: 0.4
			}
		],
		...overrides
	};
}

function makeSummary(overrides: Partial<SwarmSummary> = {}): SwarmSummary {
	return {
		id: 'swarm-ui',
		title: 'Desktop Swarm UI',
		repo_path: '/repo/demo',
		status: 'active',
		head: 2,
		member_counts: { total: 3, waiting: 1, working: 1, stopped: 0, killed: 1 },
		active_profiles: ['dev-b'],
		channels: [
			{ name: 'main', archived: false },
			{ name: 'ui', archived: false }
		],
		created_at: '2026-12-26T00:00:00Z',
		updated_at: '2026-12-26T00:01:00Z',
		...overrides
	};
}

function makeDetail(overrides: Partial<SwarmDetailResponse> = {}): SwarmDetailResponse {
	return {
		id: 'swarm-ui',
		repo_path: '/repo/demo',
		title: 'Desktop Swarm UI',
		status: 'active',
		head: 2,
		etag: 'etag-1',
		unchanged: false,
		delta: false,
		member_counts: { total: 3, waiting: 1, working: 1, stopped: 0, killed: 1 },
		active_profiles: ['dev-b'],
		stalled: [],
		plan: {
			version: 1,
			goal: {
				title: 'Ship Swarm View',
				line: 'Full desktop observability and controls for swarms.'
			},
			tasks: {
				'ui-1': 'Build Overview and Board tabs',
				'ui-2': 'Build Members tab with failover history'
			},
			threads: [
				{
					id: 'phase-4',
					title: 'Phase 4 Frontend',
					goal: 'Deliver desktop components',
					tasks: ['ui-1', 'ui-2']
				}
			],
			updated_at: '2026-12-26T00:01:00Z'
		},
		roster: {
			version: 1,
			id: 'swarm-ui',
			title: 'Desktop Swarm UI',
			repo_path: '/repo/demo',
			status: 'active',
			created_at: '2026-12-26T00:00:00Z',
			updated_at: '2026-12-26T00:01:00Z',
			channels: [
				{ name: 'main', archived: false },
				{ name: 'ui', archived: false }
			],
			members: {
				coordinator: {
					name: 'coordinator',
					role: 'coordinator',
					state: 'waiting',
					wake_mode: 'mentions',
					wait_since: 0,
					last_read_seq: 2,
					last_post_seq: 1,
					channels: ['*'],
					profile_policy: 'auto',
					active_profile: 'dev-a',
					failure: null,
					killed: false
				},
				'worker-ui': {
					name: 'worker-ui',
					role: 'worker',
					state: 'working',
					wake_mode: 'mentions',
					wait_since: 1,
					last_read_seq: 2,
					last_post_seq: 2,
					channels: ['main', 'ui'],
					workspace_mode: 'worktree',
					worktree_path: '/repo/demo/.worktrees/ui',
					branch: 'swarm/worker-ui',
					model: 'gemini-2.5-pro',
					profile_policy: 'pool_round_robin',
					active_profile: 'dev-b',
					active_task_id: 'task-42',
					account_history: [
						{
							seq: 1,
							task_id: 'task-42',
							profile: 'dev-a',
							outcome: 'rate_limited',
							at: '2026-12-26T00:00:30Z'
						},
						{
							seq: 2,
							task_id: 'task-42',
							profile: 'dev-b',
							outcome: 'completed',
							at: '2026-12-26T00:01:00Z'
						}
					],
					failure: null,
					killed: false
				},
				'old-worker': {
					name: 'old-worker',
					role: 'worker',
					state: 'killed',
					wake_mode: 'mentions',
					wait_since: 0,
					last_read_seq: 0,
					last_post_seq: 0,
					channels: ['main'],
					profile_policy: 'auto',
					active_profile: 'dev-a',
					failure: null,
					killed: true
				}
			}
		},
		messages: [
			{
				seq: 1,
				agent: 'coordinator',
				channel: 'main',
				text: 'Kickoff @worker-ui for Phase 4',
				time: '2026-12-26T00:00:05Z',
				kind: 'post',
				mentions: ['worker-ui'],
				all: false,
				channel_mentions: [],
				control: null
			},
			{
				seq: 2,
				agent: 'worker-ui',
				channel: 'ui',
				text: 'Following #1 — tabs are ready',
				time: '2026-12-26T00:01:00Z',
				kind: 'post',
				mentions: [],
				all: false,
				channel_mentions: [],
				control: null,
				execution: {
					task_id: 'task-42',
					profile: 'dev-b',
					model: 'gemini-2.5-pro',
					failover_from: 'dev-a',
					failover_reason: '429'
				}
			}
		],
		...overrides
	};
}

describe('SwarmView', () => {
	beforeEach(() => {
		globalThis.localStorage?.clear();
		Element.prototype.scrollIntoView = vi.fn();
	});

	afterEach(() => {
		vi.restoreAllMocks();
	});

	it('renders empty state when repo has no swarms and creates a new swarm via POST', async () => {
		const fleet = new FleetState();
		fleet.extraProjects = ['/repo/empty'];
		let created = false;
		const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
			const url = String(input);
			if (url.endsWith('/api/v1/swarms') && init?.method === 'POST') {
				created = true;
				const body = JSON.parse(String(init.body));
				expect(body.title).toBe('Launch Swarm');
				expect(body.repo_path).toBe('/repo/empty');
				return jsonResponse({ id: 'swarm-ui', dir: '/repo/empty/.multigravity/swarms/swarm-ui', status: 'active', roster: makeDetail().roster }, 201);
			}
			if (url.includes('/api/v1/swarms/swarm-ui/metrics')) {
				return jsonResponse({ error: 'not found' }, 404);
			}
			if (url.includes('/api/v1/swarms/swarm-ui')) {
				return jsonResponse(makeDetail());
			}
			if (url.includes('/api/v1/swarms?')) {
				return jsonResponse(created ? [makeSummary()] : []);
			}
			return jsonResponse({ error: 'unexpected ' + url }, 404);
		});
		vi.stubGlobal('fetch', fetchMock);

		render(SwarmView, {
			context: new Map([[FLEET_KEY, fleet]])
		});

		await waitFor(() => {
			expect(screen.getByTestId('swarm-empty-state')).toBeInTheDocument();
		});

		await fireEvent.click(screen.getAllByRole('button', { name: 'New Swarm' })[0]);
		await fireEvent.input(screen.getByLabelText('Title'), { target: { value: 'Launch Swarm' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Create Swarm' }));

		await waitFor(() => {
			expect(screen.getByText('Ship Swarm View')).toBeInTheDocument();
		});
		expect(fetchMock).toHaveBeenCalledWith(
			expect.stringContaining('/api/v1/swarms'),
			expect.objectContaining({ method: 'POST' })
		);
	});

	it('renders overview, board citation jump/failover/post, members actions, and SSE incremental refresh', async () => {
		const fleet = new FleetState();
		fleet.extraProjects = ['/repo/demo'];
		const swarm = new SwarmState(fleet.api);

		const applyPreview: SwarmApplyResult = {
			task_id: 'task-42',
			worktree_id: 'wt-42',
			base_repo_path: '/repo/demo',
			files_applied: 3,
			additions: 42,
			deletions: 7,
			dry_run: true,
			pruned: false
		};

		const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
			const url = String(input);
			const method = init?.method ?? 'GET';
			if (url.includes('/members/worker-ui/apply') && method === 'POST') {
				const body = JSON.parse(String(init?.body ?? '{}'));
				return jsonResponse({ ...applyPreview, dry_run: Boolean(body.dry_run) });
			}
			if (url.includes('/members/worker-ui') && method === 'PATCH') {
				const body = JSON.parse(String(init?.body ?? '{}'));
				expect(body.model).toBe('gemini-2.5-flash');
				const base = makeDetail();
				if (base.roster) {
					base.roster.members['worker-ui'].model = 'gemini-2.5-flash';
				}
				return jsonResponse({ member: base.roster?.members['worker-ui'] });
			}
			if (url.includes('/messages') && method === 'POST') {
				const body = JSON.parse(String(init?.body ?? '{}'));
				return jsonResponse(
					{
						seq: 3,
						woken: ['worker-ui'],
						message: {
							seq: 3,
							agent: body.agent,
							channel: body.channel,
							text: body.text,
							time: '2026-12-26T00:02:00Z',
							kind: 'post',
							mentions: [],
							all: false,
							channel_mentions: [],
							control: null
						}
					},
					201
				);
			}
			if (url.includes('/api/v1/swarms/swarm-ui/metrics')) {
				return jsonResponse(makeMetrics());
			}
			if (url.includes('/api/v1/swarms/swarm-ui')) {
				if (url.includes('etag=etag-1')) {
					return jsonResponse({
						id: 'swarm-ui',
						etag: 'etag-2',
						head: 3,
						unchanged: false,
						delta: true,
						messages: [
							{
								seq: 3,
								agent: 'worker-ui',
								channel: 'main',
								text: 'Incremental SSE update',
								time: '2026-12-26T00:02:30Z',
								kind: 'post',
								mentions: [],
								all: false,
								channel_mentions: [],
								control: null
							}
						]
					});
				}
				return jsonResponse(makeDetail());
			}
			if (url.includes('/api/v1/swarms?')) {
				return jsonResponse([makeSummary()]);
			}
			return jsonResponse({ error: 'unexpected ' + url }, 404);
		});
		vi.stubGlobal('fetch', fetchMock);

		render(SwarmView, {
			props: { swarmState: swarm },
			context: new Map([[FLEET_KEY, fleet]])
		});

		// Overview renders plan.json goal & threads
		await waitFor(() => {
			expect(screen.getByText('Ship Swarm View')).toBeInTheDocument();
		});
		expect(screen.getByText('Phase 4 Frontend')).toBeInTheDocument();
		expect(screen.getByText('Build Overview and Board tabs')).toBeInTheDocument();

		// Overview renders efficiency metrics section
		const metricsSection = await screen.findByTestId('swarm-metrics-section');
		expect(within(metricsSection).getByText('50%')).toBeInTheDocument();
		expect(within(metricsSection).getByText('100%')).toBeInTheDocument();
		expect(within(metricsSection).getAllByText('40%').length).toBeGreaterThanOrEqual(1);
		expect(within(metricsSection).getByText('—')).toBeInTheDocument();
		expect(within(metricsSection).getAllByText('1,500').length).toBeGreaterThanOrEqual(1);
		expect(within(metricsSection).getByText('+42')).toBeInTheDocument();
		expect(within(metricsSection).getByText('-7')).toBeInTheDocument();
		expect(within(metricsSection).getByText('dev-b · gemini-2.5-pro')).toBeInTheDocument();
		expect(within(metricsSection).getByText('1/1')).toBeInTheDocument();

		// Switch to Board tab
		await fireEvent.click(screen.getByRole('tab', { name: /Board/ }));
		expect(screen.getByTestId('swarm-failover-badge-2')).toHaveTextContent('dev-a → 429 → dev-b');

		// Filter to #ui channel
		await fireEvent.click(screen.getByRole('button', { name: '#ui' }));
		expect(screen.queryByTestId('swarm-msg-1')).not.toBeInTheDocument();
		expect(screen.getByTestId('swarm-msg-2')).toBeInTheDocument();

		// Clicking #1 citation clears filter and highlights #1
		await fireEvent.click(screen.getByRole('button', { name: '#1' }));
		await waitFor(() => {
			expect(screen.getByTestId('swarm-msg-1')).toHaveAttribute('data-highlighted', 'true');
		});

		// Post a message from composer
		await fireEvent.input(screen.getByLabelText('Message'), {
			target: { value: 'Looks great!' }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		await waitFor(() => {
			expect(screen.getByText('Looks great!')).toBeInTheDocument();
		});

		// Switch to Members tab
		await fireEvent.click(screen.getByRole('tab', { name: /Members/ }));
		expect(screen.getByTestId('swarm-member-profile-worker-ui')).toHaveTextContent('dev-b');
		expect(screen.getByTestId('swarm-member-history-worker-ui')).toHaveTextContent(
			'dev-a (rate_limited) → dev-b (completed)'
		);
		expect(screen.queryByTestId('swarm-member-old-worker')).not.toBeInTheDocument();

		// Show killed toggle reveals killed worker
		await fireEvent.click(screen.getByLabelText(/Show killed/));
		expect(screen.getByTestId('swarm-member-old-worker')).toBeInTheDocument();

		// Switch model (PATCH)
		const workerCard = screen.getByTestId('swarm-member-worker-ui');
		await fireEvent.click(within(workerCard).getByRole('button', { name: 'Switch model' }));
		await fireEvent.input(screen.getByLabelText('Model for worker-ui'), {
			target: { value: 'gemini-2.5-flash' }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Save model' }));
		await waitFor(() => {
			expect(fetchMock).toHaveBeenCalledWith(
				expect.stringContaining('/members/worker-ui?repo=%2Frepo%2Fdemo'),
				expect.objectContaining({ method: 'PATCH' })
			);
		});

		// Wait for detail refresh after PATCH so action buttons re-enable
		await waitFor(() => {
			expect(within(workerCard).getByRole('button', { name: 'Apply worktree' })).not.toBeDisabled();
		});

		// Apply worktree dry run preview -> apply now
		await fireEvent.click(within(workerCard).getByRole('button', { name: 'Apply worktree' }));
		await waitFor(() => {
			expect(screen.getByTestId('swarm-apply-preview-worker-ui')).toHaveTextContent(
				'Dry run: 3 file(s) (+42 / -7)'
			);
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Apply now' }));
		await waitFor(() => {
			expect(screen.getByText('Applied 3 file(s) (+42 / -7)')).toBeInTheDocument();
		});

		// SSE event triggers incremental refresh with etag/since
		swarm.handleSseEvent({
			type: 'swarm_board_post',
			data: { swarm_id: 'swarm-ui', seq: 3 }
		});
		await waitFor(() => {
			expect(fetchMock).toHaveBeenCalledWith(
				expect.stringMatching(/etag=etag-1/),
				expect.anything()
			);
		});
		expect(fetchMock).toHaveBeenCalledWith(
			expect.stringMatching(/since=/),
			expect.anything()
		);
	});

	it('falls back gracefully when /metrics returns 404', async () => {
		const fleet = new FleetState();
		fleet.extraProjects = ['/repo/demo'];
		const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
			const url = String(input);
			if (url.includes('/api/v1/swarms/swarm-ui/metrics')) {
				return jsonResponse({ error: 'not found' }, 404);
			}
			if (url.includes('/api/v1/swarms/swarm-ui')) {
				return jsonResponse(makeDetail());
			}
			if (url.includes('/api/v1/swarms?')) {
				return jsonResponse([makeSummary()]);
			}
			return jsonResponse({ error: 'unexpected ' + url }, 404);
		});
		vi.stubGlobal('fetch', fetchMock);

		render(SwarmView, {
			context: new Map([[FLEET_KEY, fleet]])
		});

		await waitFor(() => {
			expect(screen.getByText('Ship Swarm View')).toBeInTheDocument();
		});
		expect(screen.queryByTestId('swarm-metrics-section')).not.toBeInTheDocument();
		expect(screen.queryByRole('alert')).not.toBeInTheDocument();
	});
});
