<script lang="ts">
	import { SvelteMap } from 'svelte/reactivity';
	import Activity from '@lucide/svelte/icons/activity';
	import HardDrive from '@lucide/svelte/icons/hard-drive';
	import Layers from '@lucide/svelte/icons/layers';
	import type {
		ProfileStat,
		ProfileStatsReport,
		QuotaHistoryFleetResponse,
		QuotaHistorySeries
	} from '$lib/types';
	import { formatTokens } from '$lib/utils/format';

	type Props = {
		quotaHistory?: QuotaHistoryFleetResponse | null;
		statsReport?: ProfileStatsReport | null;
	};

	let { quotaHistory = null, statsReport = null }: Props = $props();

	type MergedUsageRow = {
		profile: string;
		tokens: number;
		promptTokens: number;
		completionTokens: number;
		samples: number;
		diskSize: string;
		extensions: number | null;
	};

	const summary = $derived(
		quotaHistory?.summary ?? {
			samples: 0,
			prompt_tokens: 0,
			completion_tokens: 0,
			total_tokens: 0
		}
	);

	const rows = $derived.by(() => {
		const map = new SvelteMap<string, MergedUsageRow>();
		const ensure = (profile: string): MergedUsageRow => {
			let entry = map.get(profile);
			if (!entry) {
				entry = {
					profile,
					tokens: 0,
					promptTokens: 0,
					completionTokens: 0,
					samples: 0,
					diskSize: '—',
					extensions: null
				};
				map.set(profile, entry);
			}
			return entry;
		};

		for (const series of (quotaHistory?.profiles ?? []) as QuotaHistorySeries[]) {
			const row = ensure(series.profile);
			row.tokens = series.summary?.total_tokens ?? 0;
			row.promptTokens = series.summary?.prompt_tokens ?? 0;
			row.completionTokens = series.summary?.completion_tokens ?? 0;
			row.samples = series.summary?.samples ?? 0;
		}
		for (const stat of (statsReport?.profiles ?? []) as ProfileStat[]) {
			if (!stat.name || stat.name.startsWith('.')) continue;
			const row = ensure(stat.name);
			row.diskSize = stat.size || '—';
			row.extensions = stat.extension_count;
		}

		return [...map.values()].sort(
			(a, b) => b.tokens - a.tokens || a.profile.localeCompare(b.profile)
		);
	});

	const maxTokens = $derived(Math.max(1, ...rows.map((r) => r.tokens)));
</script>

{#if rows.length > 0 || summary.samples > 0 || statsReport?.total_size}
	<section class="space-y-3" aria-label="Uso de tokens e armazenamento">
		<div class="flex flex-wrap items-center justify-between gap-2">
			<h2 class="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
				Uso &amp; Armazenamento
			</h2>
			{#if summary.samples > 0}
				<span class="text-xs font-mono tabular-nums text-muted-foreground">
					{summary.samples}
					{summary.samples === 1 ? 'amostra' : 'amostras'}
				</span>
			{/if}
		</div>

		<div class="grid grid-cols-1 @sm:grid-cols-3 gap-3">
			<div class="min-w-0 rounded-lg border border-border bg-card p-4 space-y-1">
				<div class="flex items-center justify-between gap-2 text-xs text-muted-foreground">
					<span class="min-w-0 truncate">Tokens (30d)</span>
					<Activity class="size-4 shrink-0" aria-hidden="true" />
				</div>
				<div class="text-2xl font-semibold font-mono tabular-nums text-foreground">
					{summary.total_tokens > 0 ? formatTokens(summary.total_tokens) : '—'}
				</div>
				{#if summary.total_tokens > 0}
					<div class="text-xs font-mono tabular-nums text-muted-foreground truncate">
						{formatTokens(summary.prompt_tokens)} in · {formatTokens(summary.completion_tokens)} out
					</div>
				{/if}
			</div>

			<div class="min-w-0 rounded-lg border border-border bg-card p-4 space-y-1">
				<div class="flex items-center justify-between gap-2 text-xs text-muted-foreground">
					<span class="min-w-0 truncate">Amostras</span>
					<Layers class="size-4 shrink-0" aria-hidden="true" />
				</div>
				<div class="text-2xl font-semibold font-mono tabular-nums text-foreground">
					{summary.samples > 0 ? summary.samples : '—'}
				</div>
			</div>

			<div class="min-w-0 rounded-lg border border-border bg-card p-4 space-y-1">
				<div class="flex items-center justify-between gap-2 text-xs text-muted-foreground">
					<span class="min-w-0 truncate">Disco total</span>
					<HardDrive class="size-4 shrink-0" aria-hidden="true" />
				</div>
				<div class="text-2xl font-semibold font-mono tabular-nums text-foreground">
					{statsReport?.total_size || '—'}
				</div>
			</div>
		</div>

		{#if rows.length > 0}
			<div class="grid grid-cols-1 @lg:grid-cols-2 @3xl:grid-cols-3 gap-3">
				{#each rows as row (row.profile)}
					<div class="min-w-0 rounded-lg border border-border bg-card p-4 space-y-2">
						<div class="flex items-center justify-between gap-2 min-w-0">
							<span class="truncate text-sm font-semibold text-foreground">{row.profile}</span>
							<span class="shrink-0 font-mono text-xs tabular-nums text-muted-foreground">
								{row.diskSize}
							</span>
						</div>

						{#if row.tokens > 0}
							<div class="space-y-1">
								<div
									class="flex items-center justify-between text-xs font-mono tabular-nums text-muted-foreground"
								>
									<span>Tokens</span>
									<span class="text-foreground">{formatTokens(row.tokens)}</span>
								</div>
								<div class="h-1.5 w-full overflow-hidden rounded-full bg-hover">
									<div
										class="h-full rounded-full bg-primary mg-progress-fill"
										style:transform={`scaleX(${Math.max(0.02, Math.min(1, row.tokens / maxTokens))})`}
									></div>
								</div>
							</div>
						{/if}

						<div
							class="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground font-mono tabular-nums"
						>
							<span>{row.extensions !== null ? `${row.extensions} ext` : '— ext'}</span>
							<span>
								{row.samples > 0
									? `${row.samples} ${row.samples === 1 ? 'amostra' : 'amostras'}`
									: 'sem amostras'}
							</span>
						</div>
					</div>
				{/each}
			</div>
		{/if}
	</section>
{/if}
