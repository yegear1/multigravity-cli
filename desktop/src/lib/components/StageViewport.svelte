<script lang="ts">
	import LayoutGrid from '@lucide/svelte/icons/layout-grid';
	import Sparkles from '@lucide/svelte/icons/sparkles';
	import Terminal from '@lucide/svelte/icons/terminal';
	import AgyHubPane from '$lib/components/AgyHubPane.svelte';
	import AgyTerminalPane from '$lib/components/AgyTerminalPane.svelte';
	import DashboardView from '$lib/components/DashboardView.svelte';
	import StageHubView from '$lib/components/StageHubView.svelte';
	import StatusDot from '$lib/components/StatusDot.svelte';
	import { resolveSessionAttention } from '$lib/state/fleet';
	import { getFleet } from '$lib/state/fleet.svelte';
	import type { StageKind } from '$lib/types';
	import { pathBasename } from '$lib/utils/format';

	type Props = {
		popoutSessionId?: string | null;
		popoutHubProfile?: string | null;
	};

	let { popoutSessionId = null, popoutHubProfile = null }: Props = $props();
	const fleet = getFleet();

	let popoutHubTriggered = $state<string | null>(null);

	const popoutSession = $derived(
		popoutSessionId ? (fleet.sessions.find((s) => s.id === popoutSessionId) ?? null) : null
	);
	const popoutHub = $derived(
		popoutHubProfile ? (fleet.hubs.find((h) => h.profile === popoutHubProfile) ?? null) : null
	);

	$effect(() => {
		if (
			!popoutHubProfile ||
			fleet.loading ||
			popoutHub ||
			popoutHubTriggered === popoutHubProfile
		) {
			return;
		}
		popoutHubTriggered = popoutHubProfile;
		void fleet.openAntigravityGui(popoutHubProfile, undefined, true);
	});

	const hasHubs = $derived(fleet.hubs.length > 0);
	const hasSessions = $derived(fleet.sessions.length > 0);
	const effectiveKind = $derived<StageKind>(
		hasHubs && !hasSessions ? 'hub' : !hasHubs && hasSessions ? 'terminal' : fleet.stageKind
	);

	const sessionGridColsClass = $derived.by(() => {
		const n = fleet.sessions.length;
		if (n <= 1) return 'grid-cols-1';
		if (n <= 2) return 'grid-cols-1 lg:grid-cols-2';
		return 'grid-cols-1 md:grid-cols-2 xl:grid-cols-3';
	});

	const masterSession = $derived(fleet.selectedSession);
	const secondarySessions = $derived(fleet.sessions.filter((s) => s.id !== masterSession?.id));
</script>

<main class="flex flex-1 flex-col min-w-0 min-h-0 overflow-hidden bg-canvas">
	{#if popoutHubProfile}
		<div class="flex-1 min-h-0 p-2">
			{#if popoutHub}
				<AgyHubPane hub={popoutHub} selected isPopout />
			{:else}
				<div class="grid h-full place-items-center text-sm text-muted-foreground">
					Iniciando interface Antigravity ({popoutHubProfile})…
				</div>
			{/if}
		</div>
	{:else if popoutSessionId}
		<div class="flex-1 min-h-0 p-2">
			{#if popoutSession}
				<AgyTerminalPane session={popoutSession} selected visible isPopout />
			{:else}
				<div class="grid h-full place-items-center text-sm text-muted-foreground">
					Carregando sessão {popoutSessionId}…
				</div>
			{/if}
		</div>
	{:else if fleet.stageMode === 'dashboard'}
		<DashboardView
			profiles={fleet.profiles}
			sessions={fleet.sessions}
			hubs={fleet.hubs}
			hubLoading={fleet.hubLoading}
			quotaMap={fleet.quotaMap}
			activeProfileCount={fleet.activeProfileCount}
			attentionCount={fleet.attentionCounts.blocked + fleet.attentionCounts.quota_exhausted}
			poolQuotaAvg={fleet.poolQuotaAvg}
			totalRamMb={fleet.totalRamMb}
			quotaHistory={fleet.quotaHistory}
			statsReport={fleet.statsReport}
			onnewsession={(cwd) => fleet.openNewSession(cwd)}
			onfocussession={(id) => fleet.selectSession(id, true)}
			onfailover={(id) => void fleet.openFailover(id)}
			onlaunchide={(profile) => void fleet.launchIde(profile)}
			onopenhub={(profile) => void fleet.openAntigravityGui(profile)}
			onfocushub={(profile) => fleet.selectHub(profile, true)}
			onfailoverhub={(profile, cwd) => void fleet.openHubFailover(profile, cwd)}
		/>
	{:else if !hasHubs && !hasSessions}
		<div class="grid h-full place-items-center p-6">
			<div
				class="max-w-sm rounded-lg border border-dashed border-border bg-card p-6 text-center space-y-4"
			>
				<h2 class="text-sm font-semibold text-foreground">Nenhuma instância ativa no palco</h2>
				<p class="text-xs text-muted-foreground">
					Abra a interface oficial do Google Antigravity direto na tela ou inicie um terminal
					<span class="font-mono">agy</span>.
				</p>
				<div class="flex flex-wrap items-center justify-center gap-2">
					<button
						type="button"
						onclick={() => void fleet.openAntigravityGui('')}
						class="inline-flex items-center gap-2 rounded-md bg-primary px-3 py-2 text-xs font-medium text-primary-foreground hover:opacity-90 tactile-press"
					>
						<Sparkles class="size-4" aria-hidden="true" />
						<span>Abrir Interface Antigravity</span>
					</button>
					<button
						type="button"
						onclick={() => fleet.openNewSession('')}
						class="inline-flex items-center gap-2 rounded-md border border-border bg-surface-raised px-3 py-2 text-xs font-medium text-foreground hover:bg-hover tactile-press"
					>
						<Terminal class="size-4" aria-hidden="true" />
						<span>Novo Terminal CLI</span>
					</button>
				</div>
			</div>
		</div>
	{:else}
		{#if hasHubs && hasSessions}
			<div
				class="flex items-center justify-between gap-2 border-b border-border bg-sidebar px-2 py-1 shrink-0"
			>
				<div
					role="tablist"
					aria-label="Tipo de visualização"
					class="inline-flex items-center gap-1 rounded-md bg-muted p-1"
				>
					<button
						type="button"
						role="tab"
						aria-selected={effectiveKind === 'hub'}
						onclick={() => fleet.setStageKind('hub')}
						class="inline-flex items-center gap-1 rounded px-2 py-1 text-xs font-medium {effectiveKind ===
						'hub'
							? 'bg-surface-raised text-foreground shadow-sm'
							: 'text-muted-foreground hover:text-foreground'}"
					>
						<LayoutGrid class="size-3" aria-hidden="true" />
						<span class="tabular-nums">Interface Antigravity ({fleet.hubs.length})</span>
					</button>
					<button
						type="button"
						role="tab"
						aria-selected={effectiveKind === 'terminal'}
						onclick={() => fleet.setStageKind('terminal')}
						class="inline-flex items-center gap-1 rounded px-2 py-1 text-xs font-medium {effectiveKind ===
						'terminal'
							? 'bg-surface-raised text-foreground shadow-sm'
							: 'text-muted-foreground hover:text-foreground'}"
					>
						<Terminal class="size-3" aria-hidden="true" />
						<span class="tabular-nums">Terminais CLI ({fleet.sessions.length})</span>
					</button>
				</div>
			</div>
		{/if}

		{#if effectiveKind === 'hub'}
			<StageHubView />
		{:else if fleet.stageMode === 'grid'}
			<div class="grid flex-1 gap-2 p-2 min-h-0 {sessionGridColsClass}">
				{#each fleet.sessions as session (session.id)}
					<AgyTerminalPane {session} selected={fleet.selectedSession?.id === session.id} visible />
				{/each}
			</div>
		{:else if fleet.stageMode === 'master' && masterSession}
			<div class="grid flex-1 grid-cols-1 lg:grid-cols-3 gap-2 p-2 min-h-0">
				<div class="lg:col-span-2 min-h-0">
					<AgyTerminalPane session={masterSession} selected visible />
				</div>
				<div class="flex flex-col gap-2 min-h-0 overflow-y-auto">
					{#each secondarySessions as session (session.id)}
						<div class="min-h-64 flex-1">
							<AgyTerminalPane {session} visible />
						</div>
					{/each}
				</div>
			</div>
		{:else if fleet.stageMode === 'focus'}
			<div class="flex flex-1 flex-col min-h-0 p-2 gap-2">
				<div class="flex items-center gap-1 overflow-x-auto pb-1 shrink-0">
					{#each fleet.sessions as session, idx (session.id)}
						<button
							type="button"
							onclick={() => fleet.selectSession(session.id)}
							class="inline-flex items-center gap-2 rounded-full border px-3 py-1 text-xs shrink-0 {fleet
								.selectedSession?.id === session.id
								? 'border-primary bg-selected text-foreground'
								: 'border-border bg-card text-muted-foreground hover:text-foreground'}"
						>
							<StatusDot state={resolveSessionAttention(session, fleet.quotaMap)} compact />
							<span class="font-mono text-xs tabular-nums">{idx + 1}</span>
							<span>{session.label || pathBasename(session.cwd)}</span>
						</button>
					{/each}
				</div>
				{#if fleet.selectedSession}
					<div class="flex-1 min-h-0">
						<AgyTerminalPane session={fleet.selectedSession} selected visible />
					</div>
				{/if}
			</div>
		{/if}
	{/if}
</main>
