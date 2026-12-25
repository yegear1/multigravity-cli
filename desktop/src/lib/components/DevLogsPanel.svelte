<script lang="ts">
	import RefreshCw from '@lucide/svelte/icons/refresh-cw';
	import ScrollText from '@lucide/svelte/icons/scroll-text';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import { getFleet } from '$lib/state/fleet.svelte';
	import type { DevLogQueryResponse } from '$lib/types';

	const fleet = getFleet();

	let levelFilter = $state('warn');
	let sourceFilter = $state('');
	let sinceId = $state(0);
	let autoRefresh = $state(false);
	let includeCrash = $state(false);
	let data = $state<DevLogQueryResponse | null>(null);
	let loading = $state(false);
	let error = $state<string | null>(null);

	function formatTime(tsMs: number): string {
		try {
			return new Date(tsMs).toLocaleTimeString('pt-BR', { hour12: false });
		} catch {
			return String(tsMs);
		}
	}

	function levelClass(level: string): string {
		if (level === 'error') return 'text-status-blocked';
		if (level === 'warn') return 'text-amber-500';
		return 'text-muted-foreground';
	}

	async function loadLogs() {
		loading = true;
		error = null;
		try {
			data = await fleet.api.getDevLogs({
				level: levelFilter || undefined,
				source: sourceFilter || undefined,
				since_id: sinceId > 0 ? sinceId : undefined,
				limit: 200,
				include_crash: includeCrash || undefined
			});
		} catch (err) {
			error = String(err);
		} finally {
			loading = false;
		}
	}

	function clearView() {
		if (data) {
			sinceId = data.latest_id;
			data = { ...data, entries: [] };
		}
	}

	$effect(() => {
		void levelFilter;
		void sourceFilter;
		void sinceId;
		void includeCrash;
		void loadLogs();
	});

	$effect(() => {
		if (!autoRefresh) return;
		const timer = setInterval(() => {
			void loadLogs();
		}, 2000);
		return () => clearInterval(timer);
	});
</script>

<aside
	aria-label="Logs de diagnóstico"
	class="flex w-80 xl:w-96 max-w-full shrink-0 flex-col border-l border-border bg-card h-full min-h-0"
>
	<div class="flex items-center justify-between border-b border-border px-3 py-2 gap-2">
		<div class="flex min-w-0 items-center gap-2 text-xs font-semibold text-foreground">
			<ScrollText class="size-4 shrink-0" aria-hidden="true" />
			<span class="truncate">Logs &amp; Erros</span>
		</div>
		<div class="flex shrink-0 items-center gap-1">
			<label class="flex items-center gap-1 text-xs text-muted-foreground cursor-pointer pr-1">
				<input type="checkbox" bind:checked={includeCrash} class="accent-primary" />
				<span>Crash</span>
			</label>
			<label class="flex items-center gap-1 text-xs text-muted-foreground cursor-pointer pr-1">
				<input type="checkbox" bind:checked={autoRefresh} class="accent-primary" />
				<span>Auto</span>
			</label>
			<button
				type="button"
				aria-label="Limpar visualização"
				onclick={clearView}
				disabled={!data || data.latest_id === 0}
				class="grid size-7 place-items-center rounded text-muted-foreground hover:bg-hover hover:text-foreground disabled:opacity-40 tactile-press"
			>
				<Trash2 class="size-3" aria-hidden="true" />
			</button>
			<button
				type="button"
				aria-label="Atualizar logs"
				onclick={() => void loadLogs()}
				disabled={loading}
				class="grid size-7 place-items-center rounded text-muted-foreground hover:bg-hover hover:text-foreground tactile-press"
			>
				<RefreshCw class="size-3 {loading ? 'animate-spin' : ''}" aria-hidden="true" />
			</button>
		</div>
	</div>

	<div class="flex items-center gap-2 border-b border-border px-3 py-2 text-xs">
		<select
			aria-label="Filtrar por nível"
			bind:value={levelFilter}
			class="flex-1 rounded border border-border bg-surface-raised px-2 py-1 text-xs text-foreground"
		>
			<option value="">Todos os níveis</option>
			<option value="error">Error</option>
			<option value="warn">Warn+</option>
			<option value="info">Info+</option>
			<option value="debug">Debug+</option>
			<option value="trace">Trace+</option>
		</select>
		<select
			aria-label="Filtrar por origem"
			bind:value={sourceFilter}
			class="flex-1 rounded border border-border bg-surface-raised px-2 py-1 text-xs text-foreground"
		>
			<option value="">Todas as origens</option>
			<option value="server">server</option>
			<option value="desktop">desktop</option>
			<option value="web">web</option>
			<option value="tauri">tauri</option>
			<option value="telemetry">telemetry</option>
			<option value="cli">cli</option>
		</select>
	</div>

	{#if data}
		<div
			class="flex items-center justify-between border-b border-border px-3 py-1 text-xs font-mono tabular-nums text-muted-foreground"
		>
			<span>{data.buffered}/{data.capacity} · drop {data.dropped}</span>
			<span>E:{data.totals.error} W:{data.totals.warn} I:{data.totals.info}</span>
		</div>
	{/if}

	<div class="flex-1 overflow-auto p-3 space-y-2 min-h-0">
		{#if error}
			<div
				class="rounded-md border border-status-blocked bg-status-blocked-soft p-2 text-xs text-foreground"
			>
				{error}
			</div>
		{:else if loading && !data}
			<p class="text-xs text-muted-foreground">Carregando logs…</p>
		{:else if !data || data.entries.length === 0}
			<p class="text-xs text-muted-foreground">Nenhum registro encontrado para o filtro atual.</p>
		{:else}
			{#each data.entries as entry (entry.id)}
				<article class="rounded-md border border-border bg-canvas p-2 text-xs space-y-1 font-mono">
					<div class="flex items-center justify-between gap-2">
						<span class="font-semibold uppercase {levelClass(entry.level)}">
							#{entry.id}
							{entry.level}
							{#if entry.repeat_count && entry.repeat_count > 1}
								<span class="ml-1 rounded bg-surface-raised px-1 py-0.5 text-muted-foreground">
									x{entry.repeat_count}
								</span>
							{/if}
						</span>
						<span class="text-muted-foreground tabular-nums">{formatTime(entry.ts_ms)}</span>
					</div>
					<div class="flex items-center justify-between gap-2 text-muted-foreground">
						<span class="truncate">{entry.source}{entry.target ? `/${entry.target}` : ''}</span>
						{#if entry.trace_id}
							<span class="shrink-0 rounded bg-surface-raised px-1 py-0.5 text-[10px]">
								{entry.trace_id}
							</span>
						{/if}
					</div>
					<div class="text-foreground break-words whitespace-pre-wrap">{entry.message}</div>
					{#if entry.fields && Object.keys(entry.fields).length > 0}
						<div class="flex flex-wrap gap-1 pt-1 border-t border-border">
							{#each Object.entries(entry.fields) as [k, v] (k)}
								<span
									class="rounded bg-surface-raised px-1.5 py-0.5 text-muted-foreground break-all"
								>
									{k}={v}
								</span>
							{/each}
						</div>
					{/if}
				</article>
			{/each}
		{/if}
		{#if data?.previous_crash}
			<details class="rounded-md border border-border bg-canvas p-2 text-xs font-mono">
				<summary class="cursor-pointer font-semibold text-muted-foreground">
					Crash anterior ({data.previous_crash.file} · {data.previous_crash.lines} linhas)
				</summary>
				<pre
					class="mt-2 max-h-48 overflow-auto whitespace-pre-wrap break-words text-[11px] text-foreground">{data
						.previous_crash.content}</pre>
			</details>
		{/if}
	</div>
</aside>
