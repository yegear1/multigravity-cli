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

	function resolveTokenColor(varName: string): string | undefined {
		const raw = getComputedStyle(document.documentElement).getPropertyValue(varName).trim();
		if (!raw) return undefined;
		const canvas = document.createElement('canvas');
		canvas.width = 1;
		canvas.height = 1;
		const ctx = canvas.getContext('2d');
		if (!ctx) return undefined;
		ctx.clearRect(0, 0, 1, 1);
		ctx.fillStyle = raw;
		ctx.fillRect(0, 0, 1, 1);
		const [r, g, b, a] = ctx.getImageData(0, 0, 1, 1).data;
		if (a === 0) return undefined;
		const toHex = (n: number) => n.toString(16).padStart(2, '0');
		return `#${toHex(r)}${toHex(g)}${toHex(b)}`;
	}

	function readTerminalTheme() {
		return {
			background: resolveTokenColor('--canvas'),
			foreground: resolveTokenColor('--ink'),
			cursor: resolveTokenColor('--accent'),
			selectionBackground: resolveTokenColor('--selection-bg'),
			selectionForeground: resolveTokenColor('--selection-ink')
		};
	}

	function readMonoFont(): string {
		const raw = getComputedStyle(document.documentElement).getPropertyValue('--font-mono').trim();
		return raw || 'ui-monospace, SFMono-Regular, Menlo, monospace';
	}

	function attachTerminal(node: HTMLDivElement) {
		let disposed = false;
		const term = new Terminal({
			cursorBlink: true,
			fontSize: 13,
			fontFamily: readMonoFont(),
			scrollback: 5000,
			theme: readTerminalTheme()
		});
		const fit = new FitAddon();
		fitAddon = fit;
		term.loadAddon(fit);
		term.open(node);

		const safeFit = () => {
			if (disposed || node.clientWidth <= 0 || node.clientHeight <= 0) return;
			try {
				fit.fit();
				conn.resize(term.rows, term.cols);
			} catch {
				// Ignore transient xterm viewport measurement errors during layout transitions
			}
		};

		const conn = connectSessionPty(fleet.api, session.id, {
			onData: (chunk) => {
				if (!disposed) term.write(chunk);
			},
			onState: (updated) => fleet.updateSessionLocal(updated),
			onTransport: (kind) => (transport = kind),
			onExit: (code) => {
				if (!disposed) term.writeln(`\r\n[sessão encerrada com código ${code}]`);
			}
		});
		pty = conn;

		const rafId = requestAnimationFrame(() => safeFit());
		const inputSub = term.onData((data) => conn.sendInput(data));
		const resizeObserver = new ResizeObserver(() => {
			if (fleet.ecoMode && !visible) return;
			safeFit();
		});
		resizeObserver.observe(node);

		const unsubscribeTheme = window.UITheme?.subscribe(() => {
			if (!disposed) term.options.theme = readTerminalTheme();
		});

		return () => {
			disposed = true;
			cancelAnimationFrame(rafId);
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
		if (!visible || !fitAddon || !pty || !termEl) return;
		const el = termEl;
		const timer = setTimeout(() => {
			if (el.clientWidth > 0 && el.clientHeight > 0) {
				try {
					fitAddon?.fit();
				} catch {
					// Ignore transient viewport layout error
				}
			}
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
		class="flex items-center justify-between gap-2 border-b border-border bg-card px-2 py-2 shrink-0 overflow-hidden"
	>
		<button
			type="button"
			onclick={() => fleet.selectSession(session.id)}
			class="flex flex-1 items-center gap-2 min-w-0 overflow-hidden text-left"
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
			<span class="hidden xl:inline text-xs font-mono tabular-nums text-muted-foreground shrink-0">
				{formatPct(quota?.effectivePct)}
			</span>
			<span class="hidden 2xl:inline text-xs font-mono tabular-nums text-muted-foreground shrink-0">
				{formatRam(session.ram_mb)}
			</span>
			<span
				class="hidden 2xl:inline rounded bg-muted px-1 text-xs font-mono text-muted-foreground shrink-0"
			>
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
				aria-label="Trocar conta"
				title="Trocar conta"
				class="inline-flex items-center gap-1 rounded border border-border bg-surface-raised px-2 py-1 text-xs font-medium text-foreground hover:bg-hover tactile-press"
			>
				<ArrowLeftRight class="size-3" aria-hidden="true" />
				<span class="hidden xl:inline">Trocar</span>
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
