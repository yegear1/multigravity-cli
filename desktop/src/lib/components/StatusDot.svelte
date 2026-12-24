<script lang="ts">
	import { ATTENTION_LABELS } from '$lib/state/fleet';
	import type { AttentionState } from '$lib/types';

	type Props = {
		state: AttentionState;
		showLabel?: boolean;
		compact?: boolean;
	};

	let { state, showLabel = false, compact = false }: Props = $props();

	const dotClass = $derived.by(() => {
		switch (state) {
			case 'blocked':
				return 'bg-status-blocked';
			case 'quota_exhausted':
				return 'bg-status-quota';
			case 'working':
				return 'bg-status-working';
			case 'done':
				return 'bg-status-done';
			default:
				return 'bg-status-idle';
		}
	});
</script>

<span class="inline-flex items-center gap-2 shrink-0" title={ATTENTION_LABELS[state]}>
	<span
		class="inline-block rounded-full {compact ? 'size-2' : 'size-2'} {dotClass}"
		aria-hidden="true"
	></span>
	{#if showLabel}
		<span class="text-xs font-medium text-muted-foreground">{ATTENTION_LABELS[state]}</span>
	{/if}
</span>
