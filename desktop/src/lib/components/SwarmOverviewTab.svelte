<script lang="ts">
	import CheckCircle2 from '@lucide/svelte/icons/check-circle-2';
	import GitBranch from '@lucide/svelte/icons/git-branch';
	import RefreshCw from '@lucide/svelte/icons/refresh-cw';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import Users from '@lucide/svelte/icons/users';
	import type {
		SwarmMember,
		SwarmMemberCounts,
		SwarmMetrics,
		SwarmPlan,
		SwarmRoster
	} from '$lib/types';

	type Props = {
		roster: SwarmRoster | null;
		plan: SwarmPlan | null;
		metrics?: SwarmMetrics | null;
		counts: SwarmMemberCounts;
		activeProfiles: string[];
		failoverCount: number;
		stalled: string[];
		busy: boolean;
		oncomplete: () => Promise<boolean>;
		ondelete: (force: boolean) => Promise<boolean>;
	};

	let {
		roster,
		plan,
		metrics = null,
		counts,
		activeProfiles,
		failoverCount,
		stalled,
		busy,
		oncomplete,
		ondelete
	}: Props = $props();

	let confirmingDelete = $state(false);
	let forceDelete = $state(false);

	function memberStateDot(state: SwarmMember['state'] | undefined): string {
		switch (state) {
			case 'working':
				return 'bg-status-working';
			case 'waiting':
				return 'bg-status-done';
			case 'stopped':
				return 'bg-status-quota';
			case 'killed':
				return 'bg-status-blocked';
			default:
				return 'bg-status-idle';
		}
	}

	function membersForThread(taskKeys: string[]): SwarmMember[] {
		if (!roster) return [];
		const list = Object.values(roster.members).filter((m) => !m.killed);
		const lowerKeys = taskKeys.map((k) => k.toLowerCase());
		return list.filter((m) => {
			const name = m.name.toLowerCase();
			return lowerKeys.some((k) => name.includes(k) || k.includes(name));
		});
	}

	async function confirmRemove() {
		const ok = await ondelete(forceDelete);
		if (ok) {
			confirmingDelete = false;
			forceDelete = false;
		}
	}

	function formatRate(rate: number | null | undefined): string {
		if (rate === null || rate === undefined || Number.isNaN(rate)) return '—';
		return `${Math.round(rate * 100)}%`;
	}

	function formatInt(value: number): string {
		return value.toLocaleString('en-US');
	}
</script>

<div class="space-y-4" data-testid="swarm-overview-tab">
	<div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
		<div class="rounded-lg border border-border bg-card p-3 space-y-1">
			<div class="flex items-center justify-between text-xs text-muted-foreground">
				<span>Members</span>
				<Users class="size-4" aria-hidden="true" />
			</div>
			<div class="text-xl font-semibold font-mono tabular-nums text-foreground">
				{counts.working} working / {counts.total - counts.killed} active
			</div>
			<div class="text-xs font-mono tabular-nums text-muted-foreground">
				{counts.waiting} wait · {counts.stopped} stop · {counts.killed} killed
			</div>
		</div>

		<div class="rounded-lg border border-border bg-card p-3 space-y-1">
			<div class="flex items-center justify-between text-xs text-muted-foreground">
				<span>Active accounts</span>
				<CheckCircle2 class="size-4" aria-hidden="true" />
			</div>
			<div class="text-xl font-semibold font-mono tabular-nums text-foreground">
				{activeProfiles.length}
			</div>
			<div class="flex flex-wrap gap-1">
				{#if activeProfiles.length === 0}
					<span class="text-xs text-muted-foreground">None assigned</span>
				{:else}
					{#each activeProfiles as profile (profile)}
						<span
							class="rounded-full border border-border bg-surface-raised px-2 py-1 text-xs font-mono text-foreground"
						>
							{profile}
						</span>
					{/each}
				{/if}
			</div>
		</div>

		<div class="rounded-lg border border-border bg-card p-3 space-y-1">
			<div class="flex items-center justify-between text-xs text-muted-foreground">
				<span>Failovers</span>
				<RefreshCw class="size-4" aria-hidden="true" />
			</div>
			<div class="text-xl font-semibold font-mono tabular-nums text-foreground">
				{failoverCount}
			</div>
			<div class="text-xs text-muted-foreground">
				{failoverCount === 0 ? 'No account handoffs' : 'Cross-account retries'}
			</div>
		</div>

		<div class="rounded-lg border border-border bg-card p-3 space-y-1">
			<div class="flex items-center justify-between text-xs text-muted-foreground">
				<span>Stalled</span>
				<GitBranch class="size-4" aria-hidden="true" />
			</div>
			<div
				class="text-xl font-semibold font-mono tabular-nums {stalled.length > 0
					? 'text-status-quota'
					: 'text-foreground'}"
			>
				{stalled.length}
			</div>
			<div class="text-xs text-muted-foreground truncate">
				{stalled.length > 0 ? stalled.join(', ') : 'All healthy'}
			</div>
		</div>
	</div>

	{#if metrics}
		<section
			data-testid="swarm-metrics-section"
			class="rounded-lg border border-border bg-card p-4 space-y-3"
		>
			<div class="flex flex-wrap items-center justify-between gap-2">
				<h3 class="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
					Efficiency Metrics
				</h3>
				<div class="flex flex-wrap items-center gap-3 text-xs font-mono tabular-nums text-muted-foreground">
					<span>
						Tokens <span class="text-foreground">{formatInt(metrics.total_tokens)}</span>
						({formatInt(metrics.cached_tokens)} cached)
					</span>
					<span>
						Used/Wasted <span class="text-foreground">{formatInt(metrics.used_tokens)}</span> /
						<span class="text-foreground">{formatInt(metrics.wasted_tokens)}</span>
					</span>
					<span>
						Diff <span class="text-status-done">+{formatInt(metrics.total_additions)}</span> /
						<span class="text-status-blocked">-{formatInt(metrics.total_deletions)}</span>
					</span>
				</div>
			</div>

			<div class="grid grid-cols-2 sm:grid-cols-4 gap-2">
				<div class="rounded-md border border-border bg-canvas p-2 space-y-1">
					<div class="text-xs text-muted-foreground">First-pass</div>
					<div class="text-sm font-semibold font-mono tabular-nums text-foreground">
						{formatRate(metrics.first_pass_rate)}
					</div>
				</div>
				<div class="rounded-md border border-border bg-canvas p-2 space-y-1">
					<div class="text-xs text-muted-foreground">Self-heal</div>
					<div class="text-sm font-semibold font-mono tabular-nums text-foreground">
						{formatRate(metrics.self_heal_rate)}
					</div>
				</div>
				<div class="rounded-md border border-border bg-canvas p-2 space-y-1">
					<div class="text-xs text-muted-foreground">Cache hit</div>
					<div class="text-sm font-semibold font-mono tabular-nums text-foreground">
						{formatRate(metrics.cache_hit_rate)}
					</div>
				</div>
				<div class="rounded-md border border-border bg-canvas p-2 space-y-1">
					<div class="text-xs text-muted-foreground">Value retention</div>
					<div class="text-sm font-semibold font-mono tabular-nums text-foreground">
						{formatRate(metrics.value_retention_rate)}
					</div>
				</div>
			</div>

			{#if metrics.members.length > 0}
				<div class="overflow-x-auto border-t border-border pt-2">
					<table class="w-full text-left text-xs">
						<thead>
							<tr class="border-b border-border text-muted-foreground">
								<th class="py-1 pr-3 font-medium">Member</th>
								<th class="py-1 pr-3 font-medium">Profile / Model</th>
								<th class="py-1 pr-3 font-medium text-right">Turns ok/fail</th>
								<th class="py-1 pr-3 font-medium text-right">Failovers</th>
								<th class="py-1 pr-3 font-medium text-right">Tokens</th>
								<th class="py-1 pr-3 font-medium text-right">Cache%</th>
								<th class="py-1 font-medium text-right">First-pass</th>
							</tr>
						</thead>
						<tbody>
							{#each metrics.members as m (m.name)}
								<tr class="border-b border-border last:border-b-0">
									<td class="py-1 pr-3 font-mono text-foreground">{m.name}</td>
									<td class="py-1 pr-3 font-mono text-muted-foreground">
										{[m.profile, m.model].filter(Boolean).join(' · ') || '—'}
									</td>
									<td class="py-1 pr-3 font-mono tabular-nums text-right text-foreground">
										{m.completed_turns}/{m.failed_turns}
									</td>
									<td class="py-1 pr-3 font-mono tabular-nums text-right text-foreground">
										{m.failovers}
									</td>
									<td class="py-1 pr-3 font-mono tabular-nums text-right text-foreground">
										{formatInt(m.tokens_used)}
									</td>
									<td class="py-1 pr-3 font-mono tabular-nums text-right text-foreground">
										{formatRate(m.cache_hit_rate)}
									</td>
									<td class="py-1 font-mono tabular-nums text-right text-foreground">
										{formatRate(m.first_pass_rate)}
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
		</section>
	{/if}

	{#if plan}
		<section class="rounded-lg border border-border bg-card p-4 space-y-3">
			<div class="space-y-1">
				<div class="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
					Goal
				</div>
				<h2 class="text-base font-semibold text-foreground">{plan.goal.title}</h2>
				<p class="text-xs text-muted-foreground">{plan.goal.line}</p>
			</div>

			{#if plan.threads.length > 0}
				<div class="space-y-2 pt-2 border-t border-border">
					<h3 class="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
						Threads ({plan.threads.length})
					</h3>
					<div class="grid grid-cols-1 lg:grid-cols-2 gap-3">
						{#each plan.threads as thread (thread.id)}
							<article class="rounded-md border border-border bg-canvas p-3 space-y-2">
								<div class="flex items-start justify-between gap-2">
									<div class="min-w-0">
										<div class="text-xs font-semibold text-foreground">{thread.title}</div>
										{#if thread.goal}
											<p class="text-xs text-muted-foreground">{thread.goal}</p>
										{/if}
									</div>
									{#if membersForThread(thread.tasks).length > 0}
										<div class="flex items-center gap-1 shrink-0">
											{#each membersForThread(thread.tasks) as member (member.name)}
												<span
													class="inline-flex items-center gap-1 rounded-full border border-border bg-card px-2 py-1 text-xs font-mono text-foreground"
												>
													<span
														class="size-2 rounded-full {memberStateDot(member.state)}"
														aria-hidden="true"
													></span>
													<span>{member.name}</span>
												</span>
											{/each}
										</div>
									{/if}
								</div>
								{#if thread.tasks.length > 0}
									<ul class="space-y-1 border-t border-border pt-2">
										{#each thread.tasks as taskKey (taskKey)}
											<li class="text-xs text-muted-foreground flex items-start gap-2">
												<span class="font-mono text-foreground shrink-0">{taskKey}</span>
												<span>{plan.tasks[taskKey] ?? ''}</span>
											</li>
										{/each}
									</ul>
								{/if}
							</article>
						{/each}
					</div>
				</div>
			{/if}
		</section>
	{:else}
		<div class="rounded-lg border border-dashed border-border bg-card p-4 text-xs text-muted-foreground">
			No <span class="font-mono">plan.json</span> attached to this swarm yet.
		</div>
	{/if}

	{#if roster}
		<section class="rounded-lg border border-border bg-card p-4 space-y-3">
			<h3 class="text-xs font-semibold uppercase tracking-wide text-muted-foreground">Actions</h3>
			<div class="flex flex-wrap items-center gap-2">
				{#if roster.status === 'active'}
					<button
						type="button"
						disabled={busy}
						onclick={() => void oncomplete()}
						class="inline-flex items-center gap-1 rounded border border-border bg-surface-raised px-3 py-1 text-xs font-medium text-foreground hover:bg-hover disabled:opacity-50 tactile-press"
					>
						<CheckCircle2 class="size-3" aria-hidden="true" />
						<span>Mark completed</span>
					</button>
				{/if}

				{#if !confirmingDelete}
					<button
						type="button"
						disabled={busy}
						onclick={() => (confirmingDelete = true)}
						class="inline-flex items-center gap-1 rounded border border-status-blocked bg-status-blocked-soft px-3 py-1 text-xs font-medium text-status-blocked hover:opacity-90 disabled:opacity-50 tactile-press"
					>
						<Trash2 class="size-3" aria-hidden="true" />
						<span>Delete swarm</span>
					</button>
				{:else}
					<div class="flex flex-wrap items-center gap-2 rounded border border-status-blocked bg-status-blocked-soft px-3 py-1 text-xs">
						<span class="font-medium text-foreground">Delete "{roster.id}"?</span>
						<label class="inline-flex items-center gap-1 text-muted-foreground">
							<input type="checkbox" bind:checked={forceDelete} />
							<span>force</span>
						</label>
						<button
							type="button"
							disabled={busy}
							onclick={() => void confirmRemove()}
							class="rounded bg-danger px-2 py-1 text-xs font-medium text-danger-ink hover:opacity-90 disabled:opacity-50 tactile-press"
						>
							Confirm delete
						</button>
						<button
							type="button"
							onclick={() => (confirmingDelete = false)}
							class="rounded border border-border bg-card px-2 py-1 text-xs text-foreground hover:bg-hover"
						>
							Cancel
						</button>
					</div>
				{/if}
			</div>
		</section>
	{/if}
</div>
