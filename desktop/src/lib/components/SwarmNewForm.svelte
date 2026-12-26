<script lang="ts">
	import Plus from '@lucide/svelte/icons/plus';
	import X from '@lucide/svelte/icons/x';
	import type { SwarmCreateInput, SwarmProfilePolicy } from '$lib/types';

	type Props = {
		repoPath: string;
		busy: boolean;
		oncreate: (input: SwarmCreateInput) => Promise<boolean>;
		oncancel: () => void;
	};

	let { repoPath, busy, oncreate, oncancel }: Props = $props();

	let title = $state('');
	let id = $state('');
	let defaultModel = $state('');
	let profilePolicy = $state<SwarmProfilePolicy>('auto');

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		const cleanedTitle = title.trim();
		if (!cleanedTitle) return;
		const ok = await oncreate({
			title: cleanedTitle,
			id: id.trim() || undefined,
			repo_path: repoPath.trim() || undefined,
			default_model: defaultModel.trim() || undefined,
			profile_policy: profilePolicy
		});
		if (ok) {
			title = '';
			id = '';
			defaultModel = '';
			profilePolicy = 'auto';
			oncancel();
		}
	}
</script>

<form
	onsubmit={handleSubmit}
	data-testid="swarm-new-form"
	class="rounded-lg border border-border bg-card p-4 space-y-3"
>
	<div class="flex items-center justify-between gap-2">
		<h2 class="text-xs font-semibold uppercase tracking-wide text-foreground">New Swarm</h2>
		<button
			type="button"
			aria-label="Close new swarm form"
			onclick={oncancel}
			class="grid size-7 place-items-center rounded text-muted-foreground hover:bg-hover hover:text-foreground tactile-press"
		>
			<X class="size-4" aria-hidden="true" />
		</button>
	</div>

	<div class="grid grid-cols-1 md:grid-cols-2 gap-3 text-xs">
		<div class="space-y-1">
			<label for="swarm-new-title" class="text-muted-foreground">Title</label>
			<input
				id="swarm-new-title"
				type="text"
				required
				placeholder="e.g. Ship Phase 4 UI"
				bind:value={title}
				class="w-full rounded border border-border bg-surface-raised px-2 py-1 text-foreground placeholder:text-muted-foreground"
			/>
		</div>
		<div class="space-y-1">
			<label for="swarm-new-id" class="text-muted-foreground">Swarm ID (optional)</label>
			<input
				id="swarm-new-id"
				type="text"
				placeholder="phase-4-ui"
				bind:value={id}
				class="w-full rounded border border-border bg-surface-raised px-2 py-1 font-mono text-foreground placeholder:text-muted-foreground"
			/>
		</div>
		<div class="space-y-1">
			<label for="swarm-new-model" class="text-muted-foreground">Default model (optional)</label>
			<input
				id="swarm-new-model"
				type="text"
				placeholder="e.g. gemini-2.5-pro"
				bind:value={defaultModel}
				class="w-full rounded border border-border bg-surface-raised px-2 py-1 font-mono text-foreground placeholder:text-muted-foreground"
			/>
		</div>
		<div class="space-y-1">
			<label for="swarm-new-policy" class="text-muted-foreground">Profile policy</label>
			<select
				id="swarm-new-policy"
				bind:value={profilePolicy}
				class="w-full text-xs text-foreground"
			>
				<option value="auto">auto</option>
				<option value="pool_round_robin">pool_round_robin</option>
				<option value="gateway">gateway</option>
				<option value="pinned">pinned</option>
			</select>
		</div>
	</div>

	<div class="flex items-center justify-end gap-2">
		<button
			type="button"
			onclick={oncancel}
			class="rounded border border-border bg-surface-raised px-3 py-1 text-xs font-medium text-foreground hover:bg-hover tactile-press"
		>
			Cancel
		</button>
		<button
			type="submit"
			disabled={busy || !title.trim() || !repoPath.trim()}
			class="inline-flex items-center gap-1 rounded bg-primary px-3 py-1 text-xs font-medium text-primary-foreground hover:opacity-90 disabled:opacity-50 tactile-press"
		>
			<Plus class="size-3" aria-hidden="true" />
			<span>Create Swarm</span>
		</button>
	</div>
</form>
