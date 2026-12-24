<script lang="ts">
	import Plus from '@lucide/svelte/icons/plus';
	import AgyHubPane from '$lib/components/AgyHubPane.svelte';
	import StatusDot from '$lib/components/StatusDot.svelte';
	import { resolveHubAttention } from '$lib/state/fleet';
	import { getFleet } from '$lib/state/fleet.svelte';
	import { formatPct } from '$lib/utils/format';

	const fleet = getFleet();

	const gridColsClass = $derived.by(() => {
		const n = fleet.hubs.length;
		if (n <= 1) return 'grid-cols-1';
		if (n <= 2) return 'grid-cols-1 lg:grid-cols-2';
		return 'grid-cols-1 md:grid-cols-2 xl:grid-cols-3';
	});

	const masterHub = $derived(fleet.activeHub);
	const secondaryHubs = $derived(fleet.hubs.filter((h) => h.profile !== masterHub?.profile));
	const nextClosedProfile = $derived(
		fleet.profiles.find((p) => !fleet.hubMap.has(p.name))?.name ?? ''
	);
</script>

{#if fleet.stageMode === 'grid'}
	<div class="grid flex-1 gap-2 p-2 min-h-0 {gridColsClass}">
		{#each fleet.hubs as hub (hub.profile)}
			<AgyHubPane {hub} selected={fleet.activeHub?.profile === hub.profile} />
		{/each}
	</div>
{:else if fleet.stageMode === 'master' && masterHub}
	<div class="grid flex-1 grid-cols-1 lg:grid-cols-3 gap-2 p-2 min-h-0">
		<div class="lg:col-span-2 min-h-0">
			<AgyHubPane hub={masterHub} selected />
		</div>
		<div class="flex flex-col gap-2 min-h-0 overflow-y-auto">
			{#each secondaryHubs as hub (hub.profile)}
				<div class="min-h-64 flex-1">
					<AgyHubPane {hub} />
				</div>
			{/each}
		</div>
	</div>
{:else if fleet.stageMode === 'focus'}
	<div class="flex flex-1 flex-col min-h-0 p-2 gap-2">
		<div class="flex items-center gap-1 overflow-x-auto pb-1 shrink-0">
			{#each fleet.hubs as hub, idx (hub.profile)}
				<button
					type="button"
					onclick={() => fleet.selectHub(hub.profile)}
					class="inline-flex items-center gap-2 rounded-full border px-3 py-1 text-xs shrink-0 {fleet
						.activeHub?.profile === hub.profile
						? 'border-primary bg-selected text-foreground'
						: 'border-border bg-card text-muted-foreground hover:text-foreground'}"
				>
					<StatusDot state={resolveHubAttention(fleet.quotaMap.get(hub.profile))} compact />
					<span class="font-mono text-xs tabular-nums">{idx + 1}</span>
					<span class="font-medium">{hub.profile}</span>
					<span class="font-mono text-xs tabular-nums text-muted-foreground">
						{formatPct(fleet.quotaMap.get(hub.profile)?.effectivePct)}
					</span>
				</button>
			{/each}
			{#if nextClosedProfile}
				<button
					type="button"
					onclick={() => void fleet.openAntigravityGui(nextClosedProfile, undefined, true)}
					class="inline-flex items-center gap-1 rounded-full border border-dashed border-border bg-card px-3 py-1 text-xs text-muted-foreground hover:text-foreground hover:bg-hover shrink-0 tactile-press"
				>
					<Plus class="size-3" aria-hidden="true" />
					<span>Abrir conta</span>
				</button>
			{/if}
		</div>
		<div class="flex-1 min-h-0">
			{#each fleet.hubs as hub (hub.profile)}
				{#if !fleet.ecoMode || hub.profile === fleet.activeHub?.profile}
					<AgyHubPane
						{hub}
						selected={hub.profile === fleet.activeHub?.profile}
						hidden={hub.profile !== fleet.activeHub?.profile}
					/>
				{/if}
			{/each}
		</div>
	</div>
{/if}
