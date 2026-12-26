<script lang="ts">
	import UserPlus from '@lucide/svelte/icons/user-plus';
	import X from '@lucide/svelte/icons/x';
	import type {
		SwarmAddMemberInput,
		SwarmMemberRole,
		SwarmProfilePolicy,
		SwarmWorkspaceMode
	} from '$lib/types';

	type Props = {
		busy: boolean;
		onadd: (input: SwarmAddMemberInput) => Promise<boolean>;
		oncancel: () => void;
	};

	let { busy, onadd, oncancel }: Props = $props();

	let name = $state('');
	let role = $state<SwarmMemberRole>('worker');
	let model = $state('');
	let profilePolicy = $state<SwarmProfilePolicy>('auto');
	let workspaceMode = $state<SwarmWorkspaceMode>('worktree');
	let paths = $state('');
	let verify = $state('');
	let brief = $state('');

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		const cleanedName = name.trim();
		const cleanedBrief = brief.trim();
		if (!cleanedName || !cleanedBrief) return;
		const parsedPaths = paths
			.split(',')
			.map((p) => p.trim())
			.filter(Boolean);
		const ok = await onadd({
			name: cleanedName,
			role,
			model: model.trim() || undefined,
			profile_policy: profilePolicy,
			workspace_mode: workspaceMode,
			paths: parsedPaths.length > 0 ? parsedPaths : undefined,
			verify: verify.trim() || undefined,
			brief: cleanedBrief
		});
		if (ok) {
			name = '';
			model = '';
			paths = '';
			verify = '';
			brief = '';
			oncancel();
		}
	}
</script>

<form
	onsubmit={handleSubmit}
	data-testid="swarm-add-member-form"
	class="rounded-lg border border-border bg-card p-4 space-y-3"
>
	<div class="flex items-center justify-between gap-2">
		<h3 class="text-xs font-semibold uppercase tracking-wide text-foreground">Add member</h3>
		<button
			type="button"
			aria-label="Close add member form"
			onclick={oncancel}
			class="grid size-7 place-items-center rounded text-muted-foreground hover:bg-hover hover:text-foreground tactile-press"
		>
			<X class="size-4" aria-hidden="true" />
		</button>
	</div>

	<div class="grid grid-cols-1 md:grid-cols-3 gap-3 text-xs">
		<div class="space-y-1">
			<label for="swarm-member-name" class="text-muted-foreground">Name</label>
			<input
				id="swarm-member-name"
				type="text"
				required
				placeholder="worker-ui"
				bind:value={name}
				class="w-full rounded border border-border bg-surface-raised px-2 py-1 font-mono text-foreground placeholder:text-muted-foreground"
			/>
		</div>
		<div class="space-y-1">
			<label for="swarm-member-role" class="text-muted-foreground">Role</label>
			<select id="swarm-member-role" bind:value={role} class="w-full text-xs text-foreground">
				<option value="worker">worker</option>
				<option value="verifier">verifier</option>
				<option value="monitor">monitor</option>
			</select>
		</div>
		<div class="space-y-1">
			<label for="swarm-member-model" class="text-muted-foreground">Model</label>
			<input
				id="swarm-member-model"
				type="text"
				placeholder="gemini-2.5-pro"
				bind:value={model}
				class="w-full rounded border border-border bg-surface-raised px-2 py-1 font-mono text-foreground placeholder:text-muted-foreground"
			/>
		</div>
		<div class="space-y-1">
			<label for="swarm-member-policy" class="text-muted-foreground">Profile policy</label>
			<select
				id="swarm-member-policy"
				bind:value={profilePolicy}
				class="w-full text-xs text-foreground"
			>
				<option value="auto">auto</option>
				<option value="pool_round_robin">pool_round_robin</option>
				<option value="gateway">gateway</option>
				<option value="pinned">pinned</option>
			</select>
		</div>
		<div class="space-y-1">
			<label for="swarm-member-workspace" class="text-muted-foreground">Workspace mode</label>
			<select
				id="swarm-member-workspace"
				bind:value={workspaceMode}
				class="w-full text-xs text-foreground"
			>
				<option value="worktree">worktree</option>
				<option value="mirror">mirror</option>
				<option value="inherit">inherit</option>
			</select>
		</div>
		<div class="space-y-1">
			<label for="swarm-member-paths" class="text-muted-foreground">Paths (comma-separated)</label>
			<input
				id="swarm-member-paths"
				type="text"
				placeholder="desktop/src/lib"
				bind:value={paths}
				class="w-full rounded border border-border bg-surface-raised px-2 py-1 font-mono text-foreground placeholder:text-muted-foreground"
			/>
		</div>
	</div>

	<div class="space-y-1 text-xs">
		<label for="swarm-member-verify" class="text-muted-foreground">Verify command</label>
		<input
			id="swarm-member-verify"
			type="text"
			placeholder="pnpm test"
			bind:value={verify}
			class="w-full rounded border border-border bg-surface-raised px-2 py-1 font-mono text-foreground placeholder:text-muted-foreground"
		/>
	</div>

	<div class="space-y-1 text-xs">
		<label for="swarm-member-brief" class="text-muted-foreground">Brief</label>
		<textarea
			id="swarm-member-brief"
			required
			rows="2"
			placeholder="Scope, ownership, and definition of done…"
			bind:value={brief}
			class="w-full rounded border border-border bg-surface-raised px-2 py-1 text-foreground placeholder:text-muted-foreground resize-none"
		></textarea>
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
			disabled={busy || !name.trim() || !brief.trim()}
			class="inline-flex items-center gap-1 rounded bg-primary px-3 py-1 text-xs font-medium text-primary-foreground hover:opacity-90 disabled:opacity-50 tactile-press"
		>
			<UserPlus class="size-3" aria-hidden="true" />
			<span>Add member</span>
		</button>
	</div>
</form>
