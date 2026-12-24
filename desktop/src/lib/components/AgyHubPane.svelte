<script lang="ts">
	import AlertTriangle from '@lucide/svelte/icons/alert-triangle';
	import AppWindow from '@lucide/svelte/icons/app-window';
	import ArrowLeftRight from '@lucide/svelte/icons/arrow-left-right';
	import ExternalLink from '@lucide/svelte/icons/external-link';
	import Maximize2 from '@lucide/svelte/icons/maximize-2';
	import RefreshCw from '@lucide/svelte/icons/refresh-cw';
	import X from '@lucide/svelte/icons/x';
	import StatusDot from '$lib/components/StatusDot.svelte';
	import { openExternalUrl } from '$lib/api/runtime';
	import { resolveHubAttention } from '$lib/state/fleet';
	import { getFleet } from '$lib/state/fleet.svelte';
	import type { HubInstance } from '$lib/types';
	import { formatPct, pathBasename } from '$lib/utils/format';

	type Props = {
		hub: HubInstance;
		selected?: boolean;
		hidden?: boolean;
		isPopout?: boolean;
	};

	let { hub, selected = false, hidden = false, isPopout = false }: Props = $props();
	const fleet = getFleet();

	let iframeKey = $state(0);
	let iframeLoaded = $state(false);
	let iframeSlow = $state(false);

	const iframeSrc = $derived(hub.embed_url || hub.url);
	const quota = $derived(fleet.quotaMap.get(hub.profile));
	const attention = $derived(resolveHubAttention(quota));
	const best = $derived(fleet.bestCandidate(hub.profile));
	const showQuotaBanner = $derived(Boolean(quota?.exhausted || quota?.low));
	const isExhausted = $derived(Boolean(quota?.exhausted));
	const folderName = $derived(hub.cwd ? pathBasename(hub.cwd) : '');

	$effect(() => {
		const _src = iframeSrc;
		const _key = iframeKey;
		iframeLoaded = false;
		iframeSlow = false;
		const timer = setTimeout(() => {
			if (!iframeLoaded) iframeSlow = true;
		}, 8000);
		return () => clearTimeout(timer);
	});

	function reloadFrame() {
		iframeKey += 1;
	}

	function handleQuickSwitch() {
		if (best) {
			void fleet.switchHubAccount(hub.profile, best.profile, hub.cwd);
		} else {
			void fleet.openHubFailover(hub.profile, hub.cwd);
		}
	}
</script>

<section
	aria-label="Antigravity {hub.profile}"
	{hidden}
	class="flex h-full min-h-0 flex-col overflow-hidden rounded-lg border bg-canvas {hidden
		? 'hidden'
		: ''} {selected ? 'border-primary' : 'border-border'}"
>
	<header
		class="flex h-9 items-center justify-between gap-2 border-b border-border bg-card px-2 py-1 shrink-0 overflow-hidden"
	>
		<button
			type="button"
			onclick={() => fleet.selectHub(hub.profile)}
			class="flex flex-1 items-center gap-2 min-w-0 overflow-hidden text-left"
		>
			<StatusDot state={attention} compact />
			<span
				class="rounded bg-muted px-2 py-1 text-xs font-mono font-semibold text-foreground shrink-0"
			>
				{hub.profile}
			</span>
			{#if folderName}
				<span class="truncate text-xs font-medium text-foreground">{folderName}</span>
			{/if}
			<span class="hidden xl:inline text-xs font-mono tabular-nums text-muted-foreground shrink-0">
				5h {formatPct(quota?.fiveHourPct)}
			</span>
			<span class="hidden 2xl:inline text-xs font-mono tabular-nums text-muted-foreground shrink-0">
				7d {formatPct(quota?.weeklyPct)}
			</span>
		</button>

		<div class="flex items-center gap-1 shrink-0">
			<button
				type="button"
				onclick={reloadFrame}
				aria-label="Recarregar interface Antigravity"
				title="Recarregar"
				class="grid size-7 place-items-center rounded text-muted-foreground hover:bg-hover hover:text-foreground tactile-press"
			>
				<RefreshCw class="size-3" aria-hidden="true" />
			</button>
			<button
				type="button"
				onclick={(e) => {
					e.stopPropagation();
					void fleet.openHubFailover(hub.profile, hub.cwd);
				}}
				aria-label="Trocar conta Antigravity"
				title="Trocar conta"
				class="inline-flex items-center gap-1 rounded border border-border bg-surface-raised px-2 py-1 text-xs font-medium text-foreground hover:bg-hover tactile-press"
			>
				<ArrowLeftRight class="size-3" aria-hidden="true" />
				<span class="hidden xl:inline">Trocar</span>
			</button>
			<button
				type="button"
				onclick={(e) => {
					e.stopPropagation();
					void openExternalUrl(hub.url);
				}}
				aria-label="Abrir no navegador externo"
				title="Abrir externo"
				class="grid size-7 place-items-center rounded text-muted-foreground hover:bg-hover hover:text-foreground tactile-press"
			>
				<ExternalLink class="size-3" aria-hidden="true" />
			</button>
			{#if !isPopout}
				<button
					type="button"
					onclick={(e) => {
						e.stopPropagation();
						void fleet.popoutHub(hub);
					}}
					aria-label="Destacar Antigravity em nova janela"
					title="Destacar janela"
					class="grid size-7 place-items-center rounded text-muted-foreground hover:bg-hover hover:text-foreground tactile-press"
				>
					<AppWindow class="size-3" aria-hidden="true" />
				</button>
				<button
					type="button"
					onclick={(e) => {
						e.stopPropagation();
						fleet.selectHub(hub.profile, true);
					}}
					aria-label="Focar Antigravity"
					title="Focar"
					class="grid size-7 place-items-center rounded text-muted-foreground hover:bg-hover hover:text-foreground tactile-press"
				>
					<Maximize2 class="size-3" aria-hidden="true" />
				</button>
				<button
					type="button"
					onclick={(e) => {
						e.stopPropagation();
						void fleet.closeAntigravityGui(hub.profile);
					}}
					aria-label="Fechar instância Antigravity"
					title="Fechar instância"
					class="grid size-7 place-items-center rounded text-muted-foreground hover:bg-status-blocked-soft hover:text-status-blocked tactile-press"
				>
					<X class="size-3" aria-hidden="true" />
				</button>
			{/if}
		</div>
	</header>

	{#if showQuotaBanner}
		<div
			role="alert"
			class="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-2 text-xs {isExhausted
				? 'border-status-blocked bg-status-blocked-soft text-foreground'
				: 'border-status-quota bg-status-quota-soft text-foreground'}"
		>
			<div class="flex items-center gap-2 min-w-0">
				<AlertTriangle
					class="size-4 shrink-0 {isExhausted ? 'text-status-blocked' : 'text-status-quota'}"
					aria-hidden="true"
				/>
				<span class="truncate font-medium">
					{#if isExhausted}
						Cota esgotada em {hub.profile}.
					{:else}
						Cota crítica ({formatPct(quota?.effectivePct)}) em {hub.profile}.
					{/if}
				</span>
			</div>
			<button
				type="button"
				onclick={handleQuickSwitch}
				class="inline-flex items-center gap-1 rounded-md bg-primary px-2 py-1 text-xs font-medium text-primary-foreground hover:opacity-90 tactile-press shrink-0"
			>
				<ArrowLeftRight class="size-3" aria-hidden="true" />
				{#if best}
					<span>Continuar na Conta {best.profile}</span>
				{:else}
					<span>Trocar Conta</span>
				{/if}
			</button>
		</div>
	{/if}

	<div class="relative flex-1 min-h-0 w-full overflow-hidden bg-canvas">
		{#key iframeKey}
			<iframe
				src={iframeSrc}
				title="Antigravity — {hub.profile}"
				class="h-full w-full border-0 bg-canvas"
				allow="clipboard-read; clipboard-write"
				onload={() => {
					iframeLoaded = true;
					iframeSlow = false;
				}}
			></iframe>
		{/key}
		{#if !iframeLoaded && iframeSlow}
			<div
				class="absolute inset-0 grid place-items-center bg-canvas/95 p-6 text-center"
				role="status"
			>
				<div class="max-w-sm space-y-3 rounded-lg border border-border bg-card p-5">
					<p class="text-sm font-medium text-foreground">
						A interface Antigravity está demorando para responder.
					</p>
					<p class="text-xs text-muted-foreground">
						Se a tela permanecer em branco, recarregue o quadro ou abra diretamente no navegador
						externo.
					</p>
					<div class="flex flex-wrap items-center justify-center gap-2">
						<button
							type="button"
							onclick={reloadFrame}
							class="inline-flex items-center gap-1 rounded-md border border-border bg-surface-raised px-3 py-1.5 text-xs font-medium text-foreground hover:bg-hover tactile-press"
						>
							<RefreshCw class="size-3" aria-hidden="true" />
							<span>Recarregar</span>
						</button>
						<button
							type="button"
							onclick={() => void openExternalUrl(hub.url)}
							class="inline-flex items-center gap-1 rounded-md bg-primary px-3 py-1.5 text-xs font-medium text-primary-foreground hover:opacity-90 tactile-press"
						>
							<ExternalLink class="size-3" aria-hidden="true" />
							<span>Abrir externo</span>
						</button>
					</div>
				</div>
			</div>
		{/if}
	</div>
</section>
