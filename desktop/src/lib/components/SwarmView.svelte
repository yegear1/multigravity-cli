<script lang="ts">
	import { untrack } from 'svelte';
	import Network from '@lucide/svelte/icons/network';
	import Plus from '@lucide/svelte/icons/plus';
	import RefreshCw from '@lucide/svelte/icons/refresh-cw';
	import X from '@lucide/svelte/icons/x';
	import SwarmBoardTab from '$lib/components/SwarmBoardTab.svelte';
	import SwarmMembersTab from '$lib/components/SwarmMembersTab.svelte';
	import SwarmNewForm from '$lib/components/SwarmNewForm.svelte';
	import SwarmOverviewTab from '$lib/components/SwarmOverviewTab.svelte';
	import { getFleet } from '$lib/state/fleet.svelte';
	import { SwarmState } from '$lib/state/swarm.svelte';
	import type { SwarmTab } from '$lib/types';

	type Props = {
		swarmState?: SwarmState;
	};

	let { swarmState }: Props = $props();
	const fleet = getFleet();
	const ownedSwarm = new SwarmState(fleet.api);
	const swarm = $derived(swarmState ?? ownedSwarm);

	let repoInput = $state('');
	let newFormOpen = $state(false);

	$effect(() => {
		const instance = swarm;
		untrack(() => {
			const fallbackRepo = fleet.extraProjects[0] ?? '';
			instance.init(instance.repoPath || fallbackRepo);
			repoInput = instance.repoPath;
		});
		const unsub = fleet.onSwarmEvent((evt) => instance.handleSseEvent(evt));
		return () => {
			unsub();
			if (!swarmState) instance.destroy();
		};
	});

	const tabs: Array<{ id: SwarmTab; label: string }> = [
		{ id: 'overview', label: 'Overview' },
		{ id: 'board', label: 'Board' },
		{ id: 'members', label: 'Members' }
	];

	function statusBadgeClass(status: string | undefined): string {
		if (status === 'completed') return 'bg-status-done-soft text-status-done';
		if (status === 'cancelled') return 'bg-status-blocked-soft text-status-blocked';
		return 'bg-status-working-soft text-status-working';
	}

	async function handleRepoSubmit(e: SubmitEvent) {
		e.preventDefault();
		await swarm.setRepoPath(repoInput);
	}

	function handleTabKeydown(e: KeyboardEvent, idx: number) {
		if (e.key !== 'ArrowRight' && e.key !== 'ArrowLeft') return;
		e.preventDefault();
		const delta = e.key === 'ArrowRight' ? 1 : -1;
		const next = tabs[(idx + delta + tabs.length) % tabs.length];
		swarm.activeTab = next.id;
	}
</script>

<main
	data-testid="swarm-view"
	class="flex flex-1 flex-col min-w-0 min-h-0 overflow-hidden bg-canvas"
>
	<header class="border-b border-border bg-sidebar p-3 space-y-3 shrink-0">
		<div class="flex flex-wrap items-center justify-between gap-2">
			<div class="flex items-center gap-2 min-w-0">
				<Network class="size-4 text-primary shrink-0" aria-hidden="true" />
				<h1 class="text-sm font-semibold text-foreground tracking-tight">Swarm</h1>
				{#if swarm.roster}
					<span
						data-testid="swarm-status-badge"
						class="rounded-full px-2 py-1 text-xs font-mono font-medium {statusBadgeClass(
							swarm.roster.status
						)}"
					>
						{swarm.roster.status}
					</span>
				{/if}
				<span
					class="inline-flex items-center gap-1 rounded-full px-2 py-1 text-xs font-mono {fleet.connected
						? 'bg-status-done-soft text-status-done'
						: 'bg-status-quota-soft text-status-quota'}"
				>
					<span
						class="size-2 rounded-full {fleet.connected ? 'bg-status-done' : 'bg-status-quota'}"
						aria-hidden="true"
					></span>
					{fleet.connected ? 'live' : 'offline'}
				</span>
			</div>

			<div class="flex items-center gap-2">
				<button
					type="button"
					onclick={() => (newFormOpen = !newFormOpen)}
					class="inline-flex items-center gap-1 rounded bg-primary px-3 py-1 text-xs font-medium text-primary-foreground hover:opacity-90 tactile-press"
				>
					<Plus class="size-3" aria-hidden="true" />
					<span>New Swarm</span>
				</button>
				<button
					type="button"
					aria-label="Refresh swarm"
					disabled={swarm.loading || !swarm.repoPath.trim()}
					onclick={() =>
						void (swarm.selectedSwarmId
							? swarm.refreshDetail({ incremental: false })
							: swarm.loadSwarms(true))}
					class="grid size-7 place-items-center rounded border border-border bg-card text-muted-foreground hover:bg-hover hover:text-foreground disabled:opacity-40 tactile-press"
				>
					<RefreshCw class="size-3 {swarm.loading ? 'animate-spin' : ''}" aria-hidden="true" />
				</button>
				<button
					type="button"
					aria-label="Close swarm view"
					onclick={() => (fleet.swarmOpen = false)}
					class="grid size-7 place-items-center rounded border border-border bg-card text-muted-foreground hover:bg-hover hover:text-foreground tactile-press"
				>
					<X class="size-3" aria-hidden="true" />
				</button>
			</div>
		</div>

		<div class="flex flex-wrap items-center gap-2 text-xs">
			<form onsubmit={handleRepoSubmit} class="flex flex-1 min-w-64 items-center gap-2">
				<label for="swarm-repo-path" class="sr-only">Repository path</label>
				<input
					id="swarm-repo-path"
					type="text"
					placeholder="/path/to/repo"
					bind:value={repoInput}
					class="flex-1 min-w-0 rounded border border-border bg-surface-raised px-2 py-1 font-mono text-xs text-foreground placeholder:text-muted-foreground"
				/>
				<button
					type="submit"
					class="rounded border border-border bg-card px-2 py-1 text-xs font-medium text-foreground hover:bg-hover tactile-press"
				>
					Load
				</button>
			</form>

			{#if swarm.swarms.length > 0}
				<label for="swarm-selector" class="sr-only">Select swarm</label>
				<select
					id="swarm-selector"
					value={swarm.selectedSwarmId ?? ''}
					onchange={(e) => void swarm.selectSwarm((e.currentTarget as HTMLSelectElement).value)}
					class="text-xs text-foreground"
				>
					{#each swarm.swarms as s (s.id)}
						<option value={s.id}>{s.title} ({s.status})</option>
					{/each}
				</select>
			{/if}
		</div>

		{#if swarm.selectedSwarmId}
			<div role="tablist" aria-label="Swarm sections" class="flex items-center gap-1">
				{#each tabs as tab, idx (tab.id)}
					<button
						type="button"
						role="tab"
						aria-selected={swarm.activeTab === tab.id}
						onclick={() => (swarm.activeTab = tab.id)}
						onkeydown={(e) => handleTabKeydown(e, idx)}
						class="inline-flex items-center gap-1 rounded px-3 py-1 text-xs font-medium {swarm.activeTab ===
						tab.id
							? 'bg-selected text-foreground'
							: 'text-muted-foreground hover:bg-hover hover:text-foreground'}"
					>
						<span>{tab.label}</span>
						{#if tab.id === 'board'}
							<span class="font-mono tabular-nums text-muted-foreground">
								({swarm.head || swarm.messages.length})
							</span>
						{:else if tab.id === 'members'}
							<span class="font-mono tabular-nums text-muted-foreground">
								({swarm.memberCounts.total})
							</span>
						{/if}
					</button>
				{/each}
			</div>
		{/if}
	</header>

	<div class="flex-1 min-h-0 overflow-y-auto p-4 space-y-4">
		{#if swarm.error}
			<div
				role="alert"
				class="rounded-md border border-status-blocked bg-status-blocked-soft p-3 text-xs text-foreground"
			>
				{swarm.error}
			</div>
		{/if}

		{#if newFormOpen}
			<SwarmNewForm
				repoPath={repoInput || swarm.repoPath}
				busy={swarm.busy}
				oncreate={(input) => swarm.createNewSwarm({ ...input, repo_path: repoInput || swarm.repoPath })}
				oncancel={() => (newFormOpen = false)}
			/>
		{/if}

		{#if !swarm.repoPath.trim()}
			<div
				data-testid="swarm-empty-repo"
				class="rounded-lg border border-dashed border-border bg-card p-6 text-center space-y-2"
			>
				<h2 class="text-sm font-semibold text-foreground">Select a repository</h2>
				<p class="text-xs text-muted-foreground">
					Enter a repository path above to inspect or create a MultiGravity swarm.
				</p>
			</div>
		{:else if swarm.loading && swarm.swarms.length === 0}
			<div class="rounded-lg border border-border bg-card p-6 text-center text-xs text-muted-foreground">
				Loading swarms…
			</div>
		{:else if swarm.swarms.length === 0}
			<div
				data-testid="swarm-empty-state"
				class="rounded-lg border border-dashed border-border bg-card p-6 text-center space-y-3"
			>
				<h2 class="text-sm font-semibold text-foreground">No swarms found</h2>
				<p class="text-xs text-muted-foreground">
					No swarms exist yet for <span class="font-mono text-foreground">{swarm.repoPath}</span>.
				</p>
				<button
					type="button"
					onclick={() => (newFormOpen = true)}
					class="inline-flex items-center gap-1 rounded bg-primary px-3 py-1 text-xs font-medium text-primary-foreground hover:opacity-90 tactile-press"
				>
					<Plus class="size-3" aria-hidden="true" />
					<span>New Swarm</span>
				</button>
			</div>
		{:else if swarm.activeTab === 'overview'}
			<SwarmOverviewTab
				roster={swarm.roster}
				plan={swarm.plan}
				metrics={swarm.metrics}
				counts={swarm.memberCounts}
				activeProfiles={swarm.activeProfiles}
				failoverCount={swarm.failoverCount}
				stalled={swarm.stalled}
				busy={swarm.busy}
				oncomplete={() => swarm.completeSwarm()}
				ondelete={(force) => swarm.removeSwarm(force)}
			/>
		{:else if swarm.activeTab === 'board'}
			<SwarmBoardTab
				messages={swarm.filteredMessages}
				channels={swarm.channels}
				channelFilter={swarm.channelFilter}
				searchQuery={swarm.searchQuery}
				highlightedSeq={swarm.highlightedSeq}
				hasEarlier={swarm.hasEarlierMessages}
				loadingMore={swarm.loadingMore}
				busy={swarm.busy}
				onchannelfilter={(ch) => (swarm.channelFilter = ch)}
				onsearch={(v) => (swarm.searchQuery = v)}
				onjumpseq={(seq) => swarm.jumpToSeq(seq)}
				onloadearlier={() => swarm.loadEarlierMessages()}
				onsend={(input) => swarm.sendMessage(input)}
			/>
		{:else}
			<SwarmMembersTab
				members={swarm.sortedMembers}
				killedCount={swarm.memberCounts.killed}
				showKilled={swarm.showKilled}
				busy={swarm.busy}
				ontogglekilled={(next) => (swarm.showKilled = next)}
				onadd={(input) => swarm.addMember(input)}
				onswitchmodel={(name, model) => swarm.switchMemberModel(name, model)}
				onapply={(name, input) => swarm.applyMemberWorktree(name, input)}
				onkill={(name, prune) => swarm.killMemberByName(name, prune)}
			/>
		{/if}
	</div>
</main>
