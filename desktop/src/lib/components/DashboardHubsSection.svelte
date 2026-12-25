<script lang="ts">
	import ArrowLeftRight from '@lucide/svelte/icons/arrow-left-right';
	import Maximize2 from '@lucide/svelte/icons/maximize-2';
	import QuotaBar from '$lib/components/QuotaBar.svelte';
	import StatusDot from '$lib/components/StatusDot.svelte';
	import { resolveHubAttention } from '$lib/state/fleet';
	import type { HubInstance, ProfileQuotaSummary } from '$lib/types';
	import { formatPct, formatRam, pathBasename } from '$lib/utils/format';

	type Props = {
		hubs: HubInstance[];
		quotaMap: Map<string, ProfileQuotaSummary>;
		onfocushub?: (profile: string) => void;
		onfailoverhub?: (profile: string, cwd?: string) => void;
	};

	let { hubs, quotaMap, onfocushub, onfailoverhub }: Props = $props();

	function hubMeta(hub: HubInstance): string {
		const parts = [`:${hub.port}`, hub.cwd ? pathBasename(hub.cwd) : 'GUI embutida'];
		if (hub.ram_mb && hub.ram_mb > 0) parts.push(formatRam(hub.ram_mb));
		if (hub.cpu_pct && hub.cpu_pct > 0) parts.push(formatPct(hub.cpu_pct));
		return parts.join(' · ');
	}
</script>

{#if hubs.length > 0}
	<section class="space-y-3">
		<h2 class="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
			Instâncias Antigravity Abertas ({hubs.length})
		</h2>
		<div class="grid grid-cols-1 @lg:grid-cols-2 @3xl:grid-cols-3 gap-3">
			{#each hubs as hub (hub.profile)}
				<div class="min-w-0 rounded-lg border border-border bg-card p-4 space-y-3">
					<div class="min-w-0 space-y-1">
						<div class="flex items-center gap-2">
							<StatusDot state={resolveHubAttention(quotaMap.get(hub.profile))} compact />
							<span class="truncate text-sm font-semibold font-mono text-foreground">
								{hub.profile}
							</span>
						</div>
						<div class="text-xs text-muted-foreground font-mono truncate tabular-nums">
							{hubMeta(hub)}
						</div>
					</div>
					<QuotaBar label="5h" pct={quotaMap.get(hub.profile)?.fiveHourPct ?? null} />
					<div class="flex flex-wrap items-center gap-2">
						<button
							type="button"
							onclick={() => onfocushub?.(hub.profile)}
							class="inline-flex flex-1 min-w-0 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-border bg-surface-raised px-2 py-1 text-xs font-medium text-foreground hover:bg-hover tactile-press"
						>
							<Maximize2 class="size-3 shrink-0" aria-hidden="true" />
							<span>Focar</span>
						</button>
						<button
							type="button"
							onclick={() => onfailoverhub?.(hub.profile, hub.cwd)}
							class="inline-flex shrink-0 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-border bg-surface-raised px-2 py-1 text-xs font-medium text-foreground hover:bg-hover tactile-press"
						>
							<ArrowLeftRight class="size-3 shrink-0" aria-hidden="true" />
							<span>Trocar Conta</span>
						</button>
					</div>
				</div>
			{/each}
		</div>
	</section>
{/if}
