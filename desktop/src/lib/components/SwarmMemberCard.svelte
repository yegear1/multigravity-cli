<script lang="ts">
	import AlertTriangle from '@lucide/svelte/icons/alert-triangle';
	import GitMerge from '@lucide/svelte/icons/git-merge';
	import RefreshCw from '@lucide/svelte/icons/refresh-cw';
	import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import { formatFailoverTrail } from '$lib/state/swarm';
	import type { SwarmApplyInput, SwarmApplyResult, SwarmMember } from '$lib/types';

	type Props = {
		member: SwarmMember;
		busy: boolean;
		onswitchmodel: (name: string, model: string) => Promise<boolean>;
		onapply: (name: string, input: SwarmApplyInput) => Promise<SwarmApplyResult | null>;
		onkill: (name: string, pruneWorktree: boolean) => Promise<boolean>;
	};

	let { member, busy, onswitchmodel, onapply, onkill }: Props = $props();

	let modelEditing = $state(false);
	let nextModel = $state('');
	let confirmingKill = $state(false);
	let pruneWorktree = $state(false);
	let applyPreview = $state<SwarmApplyResult | null>(null);
	let applyDone = $state<SwarmApplyResult | null>(null);

	const isKilled = $derived(member.killed || member.state === 'killed');
	const isCoordinator = $derived(member.role === 'coordinator');
	const trail = $derived(formatFailoverTrail(member.account_history));
	const canApply = $derived(
		Boolean(
			member.active_task_id ||
				member.account_history?.some((entry) => entry.task_id && entry.task_id.trim())
		)
	);

	function stateDotClass(state: SwarmMember['state']): string {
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

	function openModelEditor() {
		nextModel = member.model ?? '';
		modelEditing = true;
	}

	async function saveModel(e: SubmitEvent) {
		e.preventDefault();
		if (!nextModel.trim()) return;
		const ok = await onswitchmodel(member.name, nextModel.trim());
		if (ok) modelEditing = false;
	}

	async function runDryRun() {
		applyDone = null;
		const res = await onapply(member.name, { dry_run: true });
		if (res) applyPreview = res;
	}

	async function runApply() {
		const res = await onapply(member.name, { dry_run: false });
		if (res) {
			applyPreview = null;
			applyDone = res;
		}
	}

	async function confirmKill() {
		const ok = await onkill(member.name, pruneWorktree);
		if (ok) {
			confirmingKill = false;
			pruneWorktree = false;
		}
	}
</script>

<article
	data-testid={`swarm-member-${member.name}`}
	class="rounded-lg border border-border bg-card p-3 space-y-2 {isKilled ? 'opacity-65' : ''}"
>
	<div class="flex flex-wrap items-start justify-between gap-2">
		<div class="flex flex-wrap items-center gap-2 min-w-0">
			<span class="size-2 rounded-full shrink-0 {stateDotClass(member.state)}" aria-hidden="true"
			></span>
			<span class="font-mono text-xs font-semibold text-foreground">{member.name}</span>
			<span class="rounded bg-canvas border border-border px-2 py-1 text-xs text-muted-foreground">
				{member.role}
			</span>
			<span class="text-xs font-mono text-muted-foreground">{member.state}</span>
			<span class="text-xs text-muted-foreground">wake: {member.wake_mode}</span>
		</div>

		<div class="flex flex-wrap items-center gap-2 text-xs font-mono">
			{#if member.active_profile}
				<span
					data-testid={`swarm-member-profile-${member.name}`}
					class="rounded-full bg-status-done-soft px-2 py-1 text-xs font-semibold text-status-done"
				>
					{member.active_profile}
				</span>
			{/if}
			{#if member.model}
				<span class="rounded-full border border-border bg-canvas px-2 py-1 text-foreground">
					{member.model}
				</span>
			{/if}
			<span class="rounded-full border border-border bg-canvas px-2 py-1 text-muted-foreground">
				{member.profile_policy}
			</span>
		</div>
	</div>

	{#if member.worktree_path || member.branch}
		<div class="text-xs font-mono text-muted-foreground break-all">
			{#if member.branch}branch: {member.branch}{/if}
			{#if member.branch && member.worktree_path} · {/if}
			{#if member.worktree_path}{member.worktree_path}{/if}
		</div>
	{/if}

	{#if trail}
		<div
			data-testid={`swarm-member-history-${member.name}`}
			class="flex items-start gap-2 rounded border border-border bg-canvas px-2 py-1 text-xs font-mono text-foreground"
		>
			<RefreshCw class="size-3 shrink-0 mt-1 text-muted-foreground" aria-hidden="true" />
			<span class="break-words">{trail}</span>
		</div>
	{/if}

	{#if member.failure}
		<div
			role="alert"
			class="flex items-start gap-2 rounded border border-status-blocked bg-status-blocked-soft px-2 py-1 text-xs text-foreground"
		>
			<AlertTriangle class="size-3 shrink-0 mt-1 text-status-blocked" aria-hidden="true" />
			<div class="min-w-0">
				<span class="font-mono font-semibold">{member.failure.kind}:</span>
				<span class="break-words"> {member.failure.message}</span>
			</div>
		</div>
	{/if}

	{#if applyPreview}
		<div
			data-testid={`swarm-apply-preview-${member.name}`}
			class="flex flex-wrap items-center justify-between gap-2 rounded border border-primary bg-selected px-2 py-1 text-xs"
		>
			<span class="font-mono tabular-nums text-foreground">
				Dry run: {applyPreview.files_applied} file(s) (+{applyPreview.additions} / -{applyPreview.deletions})
			</span>
			<div class="flex items-center gap-2">
				<button
					type="button"
					disabled={busy}
					onclick={() => void runApply()}
					class="rounded bg-primary px-2 py-1 text-xs font-medium text-primary-foreground hover:opacity-90 disabled:opacity-50 tactile-press"
				>
					Apply now
				</button>
				<button
					type="button"
					onclick={() => (applyPreview = null)}
					class="rounded border border-border bg-card px-2 py-1 text-xs text-foreground hover:bg-hover"
				>
					Dismiss
				</button>
			</div>
		</div>
	{/if}

	{#if applyDone}
		<div class="rounded border border-status-done bg-status-done-soft px-2 py-1 text-xs font-mono tabular-nums text-foreground">
			Applied {applyDone.files_applied} file(s) (+{applyDone.additions} / -{applyDone.deletions})
		</div>
	{/if}

	{#if !isKilled}
		<div class="flex flex-wrap items-center gap-2 pt-1 border-t border-border">
			{#if !modelEditing}
				<button
					type="button"
					disabled={busy}
					onclick={openModelEditor}
					class="inline-flex items-center gap-1 rounded border border-border bg-surface-raised px-2 py-1 text-xs font-medium text-foreground hover:bg-hover disabled:opacity-50 tactile-press"
				>
					<SlidersHorizontal class="size-3" aria-hidden="true" />
					<span>Switch model</span>
				</button>
			{:else}
				<form onsubmit={saveModel} class="flex flex-wrap items-center gap-2">
					<label for={`model-input-${member.name}`} class="sr-only">Model for {member.name}</label>
					<input
						id={`model-input-${member.name}`}
						type="text"
						placeholder="model name"
						bind:value={nextModel}
						class="rounded border border-border bg-surface-raised px-2 py-1 text-xs font-mono text-foreground"
					/>
					<button
						type="submit"
						disabled={busy || !nextModel.trim()}
						class="rounded bg-primary px-2 py-1 text-xs font-medium text-primary-foreground hover:opacity-90 disabled:opacity-50 tactile-press"
					>
						Save model
					</button>
					<button
						type="button"
						onclick={() => (modelEditing = false)}
						class="rounded border border-border bg-card px-2 py-1 text-xs text-foreground hover:bg-hover"
					>
						Cancel
					</button>
				</form>
			{/if}

			<button
				type="button"
				disabled={busy || !canApply}
				onclick={() => void runDryRun()}
				class="inline-flex items-center gap-1 rounded border border-border bg-surface-raised px-2 py-1 text-xs font-medium text-foreground hover:bg-hover disabled:opacity-40 tactile-press"
			>
				<GitMerge class="size-3" aria-hidden="true" />
				<span>Apply worktree</span>
			</button>

			{#if !confirmingKill}
				<button
					type="button"
					disabled={busy || isCoordinator}
					onclick={() => (confirmingKill = true)}
					class="inline-flex items-center gap-1 rounded border border-status-blocked bg-status-blocked-soft px-2 py-1 text-xs font-medium text-status-blocked hover:opacity-90 disabled:opacity-40 tactile-press"
				>
					<Trash2 class="size-3" aria-hidden="true" />
					<span>Kill</span>
				</button>
			{:else}
				<div class="flex flex-wrap items-center gap-2 rounded border border-status-blocked bg-status-blocked-soft px-2 py-1 text-xs">
					<span class="font-medium text-foreground">Kill permanently?</span>
					<label class="inline-flex items-center gap-1 text-muted-foreground">
						<input type="checkbox" bind:checked={pruneWorktree} />
						<span>prune worktree</span>
					</label>
					<button
						type="button"
						disabled={busy}
						onclick={() => void confirmKill()}
						class="rounded bg-danger px-2 py-1 text-xs font-medium text-danger-ink hover:opacity-90 disabled:opacity-50 tactile-press"
					>
						Confirm kill
					</button>
					<button
						type="button"
						onclick={() => (confirmingKill = false)}
						class="rounded border border-border bg-card px-2 py-1 text-xs text-foreground hover:bg-hover"
					>
						Cancel
					</button>
				</div>
			{/if}
		</div>
	{/if}
</article>
