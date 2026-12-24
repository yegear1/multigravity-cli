<script lang="ts">
	import ArrowLeftRight from '@lucide/svelte/icons/arrow-left-right';
	import Cpu from '@lucide/svelte/icons/cpu';
	import Gauge from '@lucide/svelte/icons/gauge';
	import LoaderCircle from '@lucide/svelte/icons/loader-circle';
	import Maximize2 from '@lucide/svelte/icons/maximize-2';
	import ShieldAlert from '@lucide/svelte/icons/shield-alert';
	import Sparkles from '@lucide/svelte/icons/sparkles';
	import Terminal from '@lucide/svelte/icons/terminal';
	import Users from '@lucide/svelte/icons/users';
	import DashboardHubsSection from '$lib/components/DashboardHubsSection.svelte';
	import QuotaBar from '$lib/components/QuotaBar.svelte';
	import StatusDot from '$lib/components/StatusDot.svelte';
	import { resolveSessionAttention } from '$lib/state/fleet';
	import type { AgentSession, HubInstance, ProfileInfo, ProfileQuotaSummary } from '$lib/types';
	import { formatPct, formatRam, pathBasename } from '$lib/utils/format';

	type Props = {
		profiles: ProfileInfo[];
		sessions: AgentSession[];
		hubs?: HubInstance[];
		hubLoading?: Record<string, boolean>;
		quotaMap: Map<string, ProfileQuotaSummary>;
		activeProfileCount: number;
		attentionCount: number;
		poolQuotaAvg: number | null;
		totalRamMb: number;
		onnewsession: (cwd?: string) => void;
		onfocussession: (id: string) => void;
		onfailover: (id: string) => void;
		onlaunchide: (profile: string) => void;
		onopenhub?: (profile: string) => void;
		onfocushub?: (profile: string) => void;
		onfailoverhub?: (profile: string, cwd?: string) => void;
	};

	let {
		profiles,
		sessions,
		hubs = [],
		hubLoading = {},
		quotaMap,
		activeProfileCount,
		attentionCount,
		poolQuotaAvg,
		totalRamMb,
		onnewsession,
		onfocussession,
		onfailover,
		onlaunchide,
		onopenhub,
		onfocushub,
		onfailoverhub
	}: Props = $props();
</script>

<div class="h-full overflow-y-auto p-5 space-y-6">
	<div class="flex flex-wrap items-center justify-between gap-3">
		<div>
			<h1 class="text-lg font-semibold text-foreground tracking-tight">Painel de Comando</h1>
			<p class="text-xs text-muted-foreground">
				Controle as instâncias do Google Antigravity na tela e terminais <span class="font-mono"
					>agy</span
				>.
			</p>
		</div>
		<div class="flex flex-wrap items-center gap-2">
			<button
				type="button"
				onclick={() => onopenhub?.('')}
				class="inline-flex items-center gap-2 rounded-md bg-primary px-3 py-2 text-xs font-medium text-primary-foreground hover:opacity-90 tactile-press"
			>
				<Sparkles class="size-4" aria-hidden="true" />
				<span>Abrir Antigravity</span>
			</button>
			<button
				type="button"
				onclick={() => onnewsession('')}
				class="inline-flex items-center gap-2 rounded-md border border-border bg-card px-3 py-2 text-xs font-medium text-foreground hover:bg-hover tactile-press"
			>
				<Terminal class="size-4" aria-hidden="true" />
				<span>+ Terminal CLI</span>
			</button>
		</div>
	</div>

	<div class="grid grid-cols-2 lg:grid-cols-4 gap-3">
		<div class="rounded-lg border border-border bg-card p-4 space-y-1">
			<div class="flex items-center justify-between text-xs text-muted-foreground">
				<span>Contas ativas</span>
				<Users class="size-4" aria-hidden="true" />
			</div>
			<div class="text-2xl font-semibold font-mono tabular-nums text-foreground">
				{activeProfileCount}/{profiles.length}
			</div>
		</div>
		<div class="rounded-lg border border-border bg-card p-4 space-y-1">
			<div class="flex items-center justify-between text-xs text-muted-foreground">
				<span>Aguardando atenção</span>
				<ShieldAlert
					class="size-4 {attentionCount > 0 ? 'text-status-blocked' : 'text-muted-foreground'}"
					aria-hidden="true"
				/>
			</div>
			<div
				class="text-2xl font-semibold font-mono tabular-nums {attentionCount > 0
					? 'text-status-blocked'
					: 'text-foreground'}"
			>
				{attentionCount}
			</div>
		</div>
		<div class="rounded-lg border border-border bg-card p-4 space-y-1">
			<div class="flex items-center justify-between text-xs text-muted-foreground">
				<span>Cota média do pool</span>
				<Gauge class="size-4" aria-hidden="true" />
			</div>
			<div class="text-2xl font-semibold font-mono tabular-nums text-foreground">
				{formatPct(poolQuotaAvg)}
			</div>
		</div>
		<div class="rounded-lg border border-border bg-card p-4 space-y-1">
			<div class="flex items-center justify-between text-xs text-muted-foreground">
				<span>RAM total (agy)</span>
				<Cpu class="size-4" aria-hidden="true" />
			</div>
			<div class="text-2xl font-semibold font-mono tabular-nums text-foreground">
				{formatRam(totalRamMb)}
			</div>
		</div>
	</div>

	<DashboardHubsSection {hubs} {quotaMap} {onfocushub} {onfailoverhub} />

	<section class="space-y-3">
		<h2 class="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
			Sessões CLI ({sessions.length})
		</h2>
		{#if sessions.length === 0}
			<div class="rounded-lg border border-dashed border-border bg-card p-4 text-center">
				<p class="text-xs text-muted-foreground">
					Nenhum terminal CLI em execução. Use a interface Antigravity acima ou clique em + Terminal
					CLI.
				</p>
			</div>
		{:else}
			<div class="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-3">
				{#each sessions as session (session.id)}
					<div class="rounded-lg border border-border bg-card p-4 space-y-3">
						<div class="min-w-0 space-y-1">
							<StatusDot state={resolveSessionAttention(session, quotaMap)} showLabel />
							<div class="truncate text-sm font-semibold text-foreground">
								{session.label || pathBasename(session.cwd)}
							</div>
							<div class="text-xs text-muted-foreground font-mono truncate tabular-nums">
								{session.profile} · {formatRam(session.ram_mb)}
							</div>
						</div>
						<QuotaBar label="5h" pct={quotaMap.get(session.profile)?.fiveHourPct ?? null} />
						<div class="flex items-center gap-2">
							<button
								type="button"
								onclick={() => onfocussession(session.id)}
								class="inline-flex flex-1 items-center justify-center gap-1 rounded-md border border-border bg-surface-raised px-2 py-1 text-xs font-medium text-foreground hover:bg-hover tactile-press"
							>
								<Maximize2 class="size-3" aria-hidden="true" />
								<span>Focar</span>
							</button>
							<button
								type="button"
								onclick={() => onfailover(session.id)}
								class="inline-flex items-center justify-center gap-1 rounded-md border border-border bg-surface-raised px-2 py-1 text-xs font-medium text-foreground hover:bg-hover tactile-press"
							>
								<ArrowLeftRight class="size-3" aria-hidden="true" />
								<span>Trocar</span>
							</button>
						</div>
					</div>
				{/each}
			</div>
		{/if}
	</section>

	<section class="space-y-3">
		<h2 class="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
			Contas no Pool ({profiles.length})
		</h2>
		<div class="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-3">
			{#each profiles as profile (profile.name)}
				<div class="rounded-lg border border-border bg-card p-4 space-y-3">
					<div class="min-w-0">
						<div class="truncate text-sm font-semibold text-foreground">{profile.name}</div>
						<div class="text-xs text-muted-foreground truncate">
							{profile.email || profile.type}
						</div>
					</div>
					<div class="space-y-1">
						<QuotaBar label="5h" pct={quotaMap.get(profile.name)?.fiveHourPct ?? null} />
						<QuotaBar label="7d" pct={quotaMap.get(profile.name)?.weeklyPct ?? null} />
					</div>
					<div class="flex items-center gap-2">
						<button
							type="button"
							onclick={() => onopenhub?.(profile.name)}
							disabled={Boolean(hubLoading[profile.name])}
							class="inline-flex flex-1 items-center justify-center gap-1 rounded-md bg-primary px-2 py-1 text-xs font-medium text-primary-foreground hover:opacity-90 disabled:opacity-50 tactile-press"
						>
							{#if hubLoading[profile.name]}
								<LoaderCircle class="size-3 animate-spin" aria-hidden="true" />
								<span>Abrindo…</span>
							{:else}
								<Sparkles class="size-3" aria-hidden="true" />
								<span>Abrir na tela</span>
							{/if}
						</button>
						<button
							type="button"
							onclick={() => onlaunchide(profile.name)}
							class="rounded-md border border-border bg-surface-raised px-2 py-1 text-xs font-medium text-foreground hover:bg-hover tactile-press shrink-0"
						>
							IDE
						</button>
					</div>
				</div>
			{/each}
		</div>
	</section>
</div>
