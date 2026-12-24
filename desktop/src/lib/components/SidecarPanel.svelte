<script lang="ts">
	import GitCompare from '@lucide/svelte/icons/git-compare';
	import RefreshCw from '@lucide/svelte/icons/refresh-cw';
	import { getFleet } from '$lib/state/fleet.svelte';
	import type { WorktreeStatus } from '$lib/types';

	const fleet = getFleet();
	const worktreeId = $derived(fleet.selectedSession?.worktree_id ?? null);

	let status = $state<WorktreeStatus | null>(null);
	let diffText = $state('');
	let loading = $state(false);
	let error = $state<string | null>(null);

	async function loadDiff(id: string) {
		loading = true;
		error = null;
		try {
			const [st, diff] = await Promise.all([
				fleet.api.getWorktreeStatus(id),
				fleet.api.getWorktreeDiff(id)
			]);
			status = st;
			diffText = diff;
		} catch (err) {
			error = String(err);
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		if (worktreeId) void loadDiff(worktreeId);
		else {
			status = null;
			diffText = '';
			error = null;
		}
	});
</script>

<aside
	aria-label="Diff do Git Worktree"
	class="flex w-96 shrink-0 flex-col border-l border-border bg-card h-full min-h-0"
>
	<div class="flex items-center justify-between border-b border-border px-3 py-2">
		<div class="flex items-center gap-2 text-xs font-semibold text-foreground">
			<GitCompare class="size-4" aria-hidden="true" />
			<span>Git Worktree Diff</span>
		</div>
		{#if worktreeId}
			<button
				type="button"
				aria-label="Atualizar diff"
				onclick={() => void loadDiff(worktreeId)}
				disabled={loading}
				class="grid size-7 place-items-center rounded text-muted-foreground hover:bg-hover hover:text-foreground tactile-press"
			>
				<RefreshCw class="size-3 {loading ? 'animate-spin' : ''}" aria-hidden="true" />
			</button>
		{/if}
	</div>

	<div class="flex-1 overflow-auto p-3 space-y-3 min-h-0">
		{#if !worktreeId}
			<p class="text-xs text-muted-foreground">
				A sessão selecionada não está vinculada a um Git worktree gerenciado.
			</p>
		{:else if error}
			<div
				class="rounded-md border border-status-blocked bg-status-blocked-soft p-2 text-xs text-foreground"
			>
				{error}
			</div>
		{:else if loading && !diffText}
			<p class="text-xs text-muted-foreground">Carregando diff…</p>
		{:else}
			{#if status}
				<div class="rounded-md border border-border bg-surface-raised p-2 text-xs space-y-1">
					<div class="font-mono font-semibold text-foreground">{status.worktree.branch}</div>
					<div class="text-muted-foreground font-mono tabular-nums">
						{status.is_clean
							? 'limpo'
							: `${status.modified_files?.length ?? 0} modificados · ${status.untracked_files?.length ?? 0} novos`}
					</div>
				</div>
			{/if}

			{#if diffText}
				<pre
					class="rounded-md border border-border bg-canvas p-2 font-mono text-xs leading-relaxed text-foreground overflow-x-auto whitespace-pre">{diffText}</pre>
			{:else}
				<p class="text-xs text-muted-foreground">Sem alterações pendentes no worktree.</p>
			{/if}
		{/if}
	</div>
</aside>
