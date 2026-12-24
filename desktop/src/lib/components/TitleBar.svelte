<script lang="ts">
	import Layers from '@lucide/svelte/icons/layers';
	import Minus from '@lucide/svelte/icons/minus';
	import PanelLeft from '@lucide/svelte/icons/panel-left';
	import Search from '@lucide/svelte/icons/search';
	import Square from '@lucide/svelte/icons/square';
	import X from '@lucide/svelte/icons/x';
	import ThemeMenu from '$lib/components/ThemeMenu.svelte';
	import {
		windowClose,
		windowMinimize,
		windowStartDragging,
		windowToggleMaximize
	} from '$lib/api/runtime';
	import { getFleet } from '$lib/state/fleet.svelte';

	type Props = {
		popoutTitle?: string;
	};

	let { popoutTitle }: Props = $props();
	const fleet = getFleet();
</script>

<header
	class="window-titlebar px-3"
	role="toolbar"
	tabindex="-1"
	aria-label="Barra de título"
	onmousedown={(e) => {
		if (e.target === e.currentTarget) void windowStartDragging();
	}}
>
	<div class="flex items-center gap-2 min-w-0">
		{#if !popoutTitle}
			<button
				type="button"
				aria-label="Alternar barra lateral"
				onclick={() => (fleet.sidebarOpen = !fleet.sidebarOpen)}
				class="window-titlebar-nodrag grid size-7 place-items-center rounded-md text-muted-foreground hover:bg-hover hover:text-foreground tactile-press"
			>
				<PanelLeft class="size-4" aria-hidden="true" />
			</button>
		{/if}
		<div class="flex items-center gap-2 pointer-events-none">
			<Layers class="size-4 text-primary" aria-hidden="true" />
			<span class="text-xs font-semibold tracking-tight text-foreground">
				{popoutTitle ?? 'MultiGravity Desktop'}
			</span>
		</div>
		{#if !popoutTitle}
			<span
				class="rounded-full border border-border bg-card px-2 py-1 text-xs text-muted-foreground font-mono"
			>
				{fleet.activeDeck.name}
			</span>
			<span
				class="inline-flex items-center gap-1 rounded-full px-2 py-1 text-xs font-mono {fleet.connected
					? 'bg-status-done-soft text-status-done'
					: 'bg-status-quota-soft text-status-quota'}"
			>
				<span
					class="size-2 rounded-full {fleet.connected ? 'bg-status-done' : 'bg-status-quota'}"
					aria-hidden="true"
				></span>
				{fleet.connected ? 'ao vivo' : 'offline'}
			</span>
		{/if}
	</div>

	<div class="flex items-center gap-1">
		{#if !popoutTitle}
			<button
				type="button"
				onclick={() => (fleet.goToOpen = true)}
				class="window-titlebar-nodrag flex items-center gap-2 rounded-md border border-border bg-card px-3 py-1 text-xs text-muted-foreground hover:bg-hover hover:text-foreground tactile-press"
			>
				<Search class="size-3" aria-hidden="true" />
				<span>Busca rápida</span>
				<kbd class="rounded bg-muted px-1 font-mono text-xs text-foreground">Ctrl+K</kbd>
			</button>
		{/if}

		<ThemeMenu />

		<div class="flex items-center ml-1 border-l border-border">
			<button
				type="button"
				aria-label="Minimizar janela"
				onclick={() => void windowMinimize()}
				class="window-control"
			>
				<Minus class="size-4" aria-hidden="true" />
			</button>
			<button
				type="button"
				aria-label="Maximizar ou restaurar janela"
				onclick={() => void windowToggleMaximize()}
				class="window-control"
			>
				<Square class="size-3" aria-hidden="true" />
			</button>
			<button
				type="button"
				aria-label="Fechar janela"
				onclick={() => void windowClose()}
				class="window-control window-control-close"
			>
				<X class="size-4" aria-hidden="true" />
			</button>
		</div>
	</div>
</header>
