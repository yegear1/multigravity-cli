<script lang="ts">
	import Plus from '@lucide/svelte/icons/plus';
	import AgyTerminalPane from '$lib/components/AgyTerminalPane.svelte';
	import DashboardView from '$lib/components/DashboardView.svelte';
	import StatusDot from '$lib/components/StatusDot.svelte';
	import { resolveSessionAttention } from '$lib/state/fleet';
	import { getFleet } from '$lib/state/fleet.svelte';
	import { pathBasename } from '$lib/utils/format';

	type Props = {
		popoutSessionId?: string | null;
	};

	let { popoutSessionId = null }: Props = $props();
	const fleet = getFleet();

	const popoutSession = $derived(
		popoutSessionId ? (fleet.sessions.find((s) => s.id === popoutSessionId) ?? null) : null
	);

	const gridColsClass = $derived.by(() => {
		const n = fleet.sessions.length;
		if (n <= 1) return 'grid-cols-1';
		if (n <= 2) return 'grid-cols-1 lg:grid-cols-2';
		return 'grid-cols-1 md:grid-cols-2 xl:grid-cols-3';
	});

	const masterSession = $derived(fleet.selectedSession);
	const secondarySessions = $derived(fleet.sessions.filter((s) => s.id !== masterSession?.id));
</script>

<main class="flex-1 min-w-0 min-h-0 overflow-hidden bg-canvas">
	{#if popoutSessionId}
		<div class="h-full p-2">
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
			quotaMap={fleet.quotaMap}
			activeProfileCount={fleet.activeProfileCount}
			attentionCount={fleet.attentionCounts.blocked + fleet.attentionCounts.quota_exhausted}
			poolQuotaAvg={fleet.poolQuotaAvg}
			totalRamMb={fleet.totalRamMb}
			onnewsession={(cwd) => fleet.openNewSession(cwd)}
			onfocussession={(id) => fleet.selectSession(id, true)}
			onfailover={(id) => void fleet.openFailover(id)}
			onlaunchide={(profile) => void fleet.launchIde(profile)}
		/>
	{:else if fleet.sessions.length === 0}
		<div class="grid h-full place-items-center p-6">
			<div
				class="max-w-sm rounded-lg border border-dashed border-border bg-card p-6 text-center space-y-3"
			>
				<h2 class="text-sm font-semibold text-foreground">Nenhuma sessão ativa no palco</h2>
				<p class="text-xs text-muted-foreground">
					Abra um terminal <span class="font-mono">agy</span> para acompanhar saídas em tempo real e alternar
					contas sem perder contexto.
				</p>
				<button
					type="button"
					onclick={() => fleet.openNewSession('')}
					class="inline-flex items-center gap-2 rounded-md bg-primary px-3 py-2 text-xs font-medium text-primary-foreground hover:opacity-90 tactile-press"
				>
					<Plus class="size-4" aria-hidden="true" />
					<span>Nova sessão agy</span>
				</button>
			</div>
		</div>
	{:else if fleet.stageMode === 'grid'}
		<div class="grid h-full gap-2 p-2 min-h-0 {gridColsClass}">
			{#each fleet.sessions as session (session.id)}
				<AgyTerminalPane {session} selected={fleet.selectedSession?.id === session.id} visible />
			{/each}
		</div>
	{:else if fleet.stageMode === 'master' && masterSession}
		<div class="grid h-full grid-cols-1 lg:grid-cols-3 gap-2 p-2 min-h-0">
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
		<div class="flex h-full flex-col min-h-0 p-2 gap-2">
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
						<span class="font-mono text-xs">{idx + 1}</span>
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
</main>
