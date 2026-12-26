<script lang="ts">
	import UserPlus from '@lucide/svelte/icons/user-plus';
	import SwarmAddMemberForm from '$lib/components/SwarmAddMemberForm.svelte';
	import SwarmMemberCard from '$lib/components/SwarmMemberCard.svelte';
	import type {
		SwarmAddMemberInput,
		SwarmApplyInput,
		SwarmApplyResult,
		SwarmMember
	} from '$lib/types';

	type Props = {
		members: SwarmMember[];
		killedCount: number;
		showKilled: boolean;
		busy: boolean;
		ontogglekilled: (next: boolean) => void;
		onadd: (input: SwarmAddMemberInput) => Promise<boolean>;
		onswitchmodel: (name: string, model: string) => Promise<boolean>;
		onapply: (name: string, input: SwarmApplyInput) => Promise<SwarmApplyResult | null>;
		onkill: (name: string, pruneWorktree: boolean) => Promise<boolean>;
	};

	let {
		members,
		killedCount,
		showKilled,
		busy,
		ontogglekilled,
		onadd,
		onswitchmodel,
		onapply,
		onkill
	}: Props = $props();

	let addOpen = $state(false);
</script>

<div class="space-y-3" data-testid="swarm-members-tab">
	<div class="flex flex-wrap items-center justify-between gap-2">
		<label class="inline-flex items-center gap-2 text-xs text-muted-foreground cursor-pointer">
			<input
				type="checkbox"
				checked={showKilled}
				onchange={(e) => ontogglekilled((e.currentTarget as HTMLInputElement).checked)}
			/>
			<span class="tabular-nums">Show killed ({killedCount})</span>
		</label>

		<button
			type="button"
			onclick={() => (addOpen = !addOpen)}
			class="inline-flex items-center gap-1 rounded bg-primary px-3 py-1 text-xs font-medium text-primary-foreground hover:opacity-90 tactile-press"
		>
			<UserPlus class="size-3" aria-hidden="true" />
			<span>Add member</span>
		</button>
	</div>

	{#if addOpen}
		<SwarmAddMemberForm {busy} {onadd} oncancel={() => (addOpen = false)} />
	{/if}

	{#if members.length === 0}
		<div class="rounded-lg border border-dashed border-border bg-card p-6 text-center text-xs text-muted-foreground">
			No members match the current filter.
		</div>
	{:else}
		<div class="space-y-2">
			{#each members as member (member.name)}
				<SwarmMemberCard {member} {busy} {onswitchmodel} {onapply} {onkill} />
			{/each}
		</div>
	{/if}
</div>
