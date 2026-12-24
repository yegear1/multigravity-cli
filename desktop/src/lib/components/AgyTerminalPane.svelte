<script lang="ts">
	import '@xterm/xterm/css/xterm.css';
	import { FitAddon } from '@xterm/addon-fit';
	import { Terminal } from '@xterm/xterm';
	import ArrowLeftRight from '@lucide/svelte/icons/arrow-left-right';
	import ExternalLink from '@lucide/svelte/icons/external-link';
	import Maximize2 from '@lucide/svelte/icons/maximize-2';
	import X from '@lucide/svelte/icons/x';
	import PaneBanner from '$lib/components/PaneBanner.svelte';
	import StatusDot from '$lib/components/StatusDot.svelte';
	import { connectSessionPty, type PtyConnection } from '$lib/api/pty';
	import { resolveSessionAttention } from '$lib/state/fleet';
	import { getFleet } from '$lib/state/fleet.svelte';
	import type { AgentSession } from '$lib/types';
	import { formatPct, formatRam, pathBasename } from '$lib/utils/format';

	type Props = {
		session: AgentSession;
		selected?: boolean;
		visible?: boolean;
		isPopout?: boolean;
	};

	let { session, selected = false, visible = true, isPopout = false }: Props = $props();
	const fleet = getFleet();

	let termEl = $state<HTMLDivElement | null>(null);
	let transport = $state<'ws' | 'sse' | 'disconnected'>('disconnected');
	let pty: PtyConnection | null = null;
	let fitAddon: FitAddon | null = null;

	const quota = $derived(fleet.quotaMap.get(session.profile));
	const attention = $derived(resolveSessionAttention(session, fleet.quotaMap));
	const best = $derived(fleet.bestCandidate(session.profile));

	function readTerminalTheme() {
		const css = getComputedStyle(document.documentElement);
		const read = (name: string) => css.getPropertyValue(name).trim() || undefined;
		return {
			background: read('--canvas'),
			foreground: read('--ink'),
			cursor: read('--accent'),
			selectionBackground: read('--selection-bg'),
			selectionForeground: read('--selection-ink')
		};
	}

	function attachTerminal(node: HTMLDivElement) {
		const term = new Terminal({
			cursorBlink: true,
			fontSize: 13,
			fontFamily: 'var(--font-mono)',
			scrollback: 5000,
			theme: readTerminalTheme()
		});
		const fit = new FitAddon();
		fitAddon = fit;
		term.loadAddon(fit);
		term.open(node);
		fit.fit();

		const conn = connectSessionPty(fleet.api, session.id, {
			onData: (chunk) => term.write(chunk),
			onState: (updated) => fleet.updateSessionLocal(updated),
			onTransport: (kind) => (transport = kind),
			onExit: (code) => {
				term.writeln(`\r\n[sessão encerrada com código ${code}]`);
			}
		});
		pty = conn;
		conn.resize(term.rows, term.cols);

		const inputSub = term.onData((data) => conn.sendInput(data));
		const resizeObserver = new ResizeObserver(() => {
			if (fleet.ecoMode && !visible) return;
			fit.fit();
			conn.resize(term.rows, term.cols);
		});
		resizeObserver.observe(node);

		const unsubscribeTheme = window.UITheme?.subscribe(() => {
			term.options.theme = readTerminalTheme();
		});

		return () => {
			unsubscribeTheme?.();
			resizeObserver.disconnect();
			inputSub.dispose();
			conn.close();
			pty = null;
			fitAddon = null;
			term.dispose();
		};
	}

	$effect(() => {
		if (!visible || !fitAddon || !pty) return;
		const timer = setTimeout(() => {
			fitAddon?.fit();
			pty?.markSeen();
		}, 60);
		return () => clearTimeout(timer);
	});
</script>

<section
	aria-label="Terminal agy {session.profile}"
	onfocusin={() => fleet.selectSession(session.id)}
	class="flex h-full min-h-0 flex-col overflow-hidden rounded-lg border bg-canvas {selected
		? 'border-primary'
		: 'border-border'}"
>
	<header
		class="flex items-center justify-between gap-2 border-b border-border bg-card px-3 py-2 shrink-0"
	>
		<button
			type="button"
			onclick={() => fleet.selectSession(session.id)}
			class="flex items-center gap-2 min-w-0 text-left"
		>
			<StatusDot state={attention} compact />
			<span
				class="rounded bg-muted px-2 py-1 text-xs font-mono font-semibold text-foreground shrink-0"
			>
				{session.profile}
			</span>
			<span class="truncate text-xs font-medium text-foreground">
				{session.label || pathBasename(session.cwd)}
			</span>
			<span class="hidden sm:inline text-xs font-mono tabular-nums text-muted-foreground">
				{formatPct(quota?.effectivePct)}
			</span>
			<span class="hidden md:inline text-xs font-mono tabular-nums text-muted-foreground">
				{formatRam(session.ram_mb)}
			</span>
			<span class="hidden lg:inline rounded bg-muted px-1 text-xs font-mono text-muted-foreground">
				{transport}
			</span>
		</button>

		<div class="flex items-center gap-1 shrink-0">
			<button
				type="button"
				onclick={(e) => {
					e.stopPropagation();
					void fleet.openFailover(session.id);
				}}
				class="inline-flex items-center gap-1 rounded border border-border bg-surface-raised px-2 py-1 text-xs font-medium text-foreground hover:bg-hover tactile-press"
			>
				<ArrowLeftRight class="size-3" aria-hidden="true" />
				<span class="hidden sm:inline">Trocar Conta</span>
			</button>
			{#if !isPopout}
				<button
					type="button"
					aria-label="Destacar terminal em nova janela"
					onclick={(e) => {
						e.stopPropagation();
						void fleet.popoutSession(session);
					}}
					class="grid size-7 place-items-center rounded text-muted-foreground hover:bg-hover hover:text-foreground tactile-press"
				>
					<ExternalLink class="size-3" aria-hidden="true" />
				</button>
				<button
					type="button"
					aria-label="Focar terminal"
					onclick={(e) => {
						e.stopPropagation();
						fleet.selectSession(session.id, true);
					}}
					class="grid size-7 place-items-center rounded text-muted-foreground hover:bg-hover hover:text-foreground tactile-press"
				>
					<Maximize2 class="size-3" aria-hidden="true" />
				</button>
				<button
					type="button"
					aria-label="Encerrar sessão"
					onclick={(e) => {
						e.stopPropagation();
						void fleet.closeSession(session.id);
					}}
					class="grid size-7 place-items-center rounded text-muted-foreground hover:bg-status-blocked-soft hover:text-status-blocked tactile-press"
				>
					<X class="size-3" aria-hidden="true" />
				</button>
			{/if}
		</div>
	</header>

	<PaneBanner
		{session}
		{quota}
		bestCandidate={best}
		onfailover={(id) => void fleet.openFailover(id)}
	/>

	<div
		bind:this={termEl}
		{@attach attachTerminal}
		class="flex-1 min-h-0 w-full overflow-hidden"
	></div>
</section>
