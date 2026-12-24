<script lang="ts">
	import { clampUnit, formatPct } from '$lib/utils/format';

	type Props = {
		label?: string;
		pct: number | null;
		showValue?: boolean;
	};

	let { label, pct, showValue = true }: Props = $props();

	const scale = $derived(clampUnit(pct));
	const fillClass = $derived.by(() => {
		if (pct === null) return 'bg-subtle';
		if (pct <= 5) return 'bg-status-blocked';
		if (pct <= 20) return 'bg-status-quota';
		return 'bg-status-done';
	});
</script>

<div class="flex items-center gap-2 min-w-0">
	{#if label}
		<span class="text-xs text-muted-foreground w-6 shrink-0 font-mono">{label}</span>
	{/if}
	<div class="relative h-2 flex-1 overflow-hidden rounded-full bg-hover">
		<div
			class="mg-progress-fill h-full w-full rounded-full {fillClass}"
			style:transform={`scaleX(${scale})`}
		></div>
	</div>
	{#if showValue}
		<span class="text-xs font-mono tabular-nums text-foreground w-9 text-right shrink-0">
			{formatPct(pct)}
		</span>
	{/if}
</div>
