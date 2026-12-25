<script lang="ts">
	import GitCompare from '@lucide/svelte/icons/git-compare';
	import PanelRight from '@lucide/svelte/icons/panel-right';
	import RefreshCw from '@lucide/svelte/icons/refresh-cw';
	import ScrollText from '@lucide/svelte/icons/scroll-text';
	import Wrench from '@lucide/svelte/icons/wrench';
	import StatusDot from '$lib/components/StatusDot.svelte';
	import { getFleet } from '$lib/state/fleet.svelte';
	import type { StageMode } from '$lib/types';
	import { formatPct, formatRam } from '$lib/utils/format';

	const fleet = getFleet();

	const modes: { id: StageMode; label: string }[] = [
		{ id: 'dashboard', label: 'Painel' },
		{ id: 'grid', label: 'Grade' },
		{ id: 'master', label: 'Principal' },
		{ id: 'focus', label: 'Foco' }
	];

	const authenticatedCount = $derived(fleet.authStatuses.filter((a) => a.authenticated).length);

	const statusSummary = $derived.by(() => {
		const c = fleet.attentionCounts;
		if (c.blocked > 0) return { state: 'blocked' as const, text: `${c.blocked} aguardando` };
		if (c.quota_exhausted > 0) {
			return { state: 'quota_exhausted' as const, text: `${c.quota_exhausted} sem cota` };
		}
		if (c.working > 0) return { state: 'working' as const, text: `${c.working} trabalhando` };
		if (fleet.profiles.length > 0 && fleet.authStatuses.length > 0 && authenticatedCount === 0) {
			return { state: 'idle' as const, text: 'Sem conta conectada' };
		}
		return { state: 'done' as const, text: 'Tudo certo' };
	});
</script>

<footer
	class="flex items-center justify-between border-t border-border bg-sidebar px-3 text-xs"
	style:height="var(--statusbar-h)"
>
	<div class="flex items-center gap-3 min-w-0">
		<div
			class="inline-flex items-center gap-2 rounded-full border border-border bg-card px-2 py-1 font-medium text-foreground"
		>
			<StatusDot state={statusSummary.state} compact />
			<span class="tabular-nums">{statusSummary.text}</span>
		</div>
		<span class="hidden sm:inline text-muted-foreground font-mono tabular-nums">
			RAM {formatRam(fleet.totalRamMb)}
		</span>
		<span class="hidden sm:inline text-muted-foreground font-mono tabular-nums">
			Cota {formatPct(fleet.poolQuotaAvg)}
		</span>
	</div>

	<div
		role="tablist"
		aria-label="Modo do palco"
		class="flex items-center gap-1 rounded-md bg-muted p-1"
	>
		{#each modes as mode (mode.id)}
			<button
				type="button"
				role="tab"
				aria-selected={fleet.stageMode === mode.id}
				onclick={() => fleet.setStageMode(mode.id)}
				class="rounded px-2 py-1 text-xs font-medium {fleet.stageMode === mode.id
					? 'bg-surface-raised text-foreground shadow-sm'
					: 'text-muted-foreground hover:text-foreground'}"
			>
				{mode.label}
			</button>
		{/each}
	</div>

	<div class="flex items-center gap-1">
		<button
			type="button"
			onclick={() => void fleet.refreshQuota()}
			disabled={fleet.refreshingQuota}
			aria-label="Atualizar cotas"
			class="flex items-center gap-1 rounded-md px-2 py-1 text-xs text-muted-foreground hover:bg-hover hover:text-foreground disabled:opacity-50 tactile-press"
		>
			<RefreshCw class="size-3 {fleet.refreshingQuota ? 'animate-spin' : ''}" aria-hidden="true" />
			<span class="hidden md:inline">Cotas</span>
		</button>
		<button
			type="button"
			onclick={() => (fleet.sidecarOpen = !fleet.sidecarOpen)}
			aria-pressed={fleet.sidecarOpen}
			class="flex items-center gap-1 rounded-md px-2 py-1 text-xs {fleet.sidecarOpen
				? 'bg-selected text-foreground'
				: 'text-muted-foreground hover:bg-hover hover:text-foreground'}"
		>
			<GitCompare class="size-3" aria-hidden="true" />
			<span class="hidden md:inline">Diff</span>
		</button>
		<button
			type="button"
			onclick={() => (fleet.toolbeltOpen = !fleet.toolbeltOpen)}
			aria-pressed={fleet.toolbeltOpen}
			aria-label="Alternar toolbelt"
			class="flex items-center gap-1 rounded-md px-2 py-1 text-xs {fleet.toolbeltOpen
				? 'bg-selected text-foreground'
				: 'text-muted-foreground hover:bg-hover hover:text-foreground'}"
		>
			<Wrench class="size-3" aria-hidden="true" />
			<span class="hidden md:inline">Toolbelt</span>
		</button>
		<button
			type="button"
			onclick={() => (fleet.logsOpen = !fleet.logsOpen)}
			aria-pressed={fleet.logsOpen}
			aria-label="Alternar logs"
			class="flex items-center gap-1 rounded-md px-2 py-1 text-xs {fleet.logsOpen
				? 'bg-selected text-foreground'
				: 'text-muted-foreground hover:bg-hover hover:text-foreground'}"
		>
			<ScrollText class="size-3" aria-hidden="true" />
			<span class="hidden md:inline">Logs</span>
		</button>
		<button
			type="button"
			onclick={() => (fleet.inspectorOpen = !fleet.inspectorOpen)}
			aria-pressed={fleet.inspectorOpen}
			aria-label="Alternar inspetor"
			class="flex items-center gap-1 rounded-md px-2 py-1 text-xs {fleet.inspectorOpen
				? 'bg-selected text-foreground'
				: 'text-muted-foreground hover:bg-hover hover:text-foreground'}"
		>
			<PanelRight class="size-3" aria-hidden="true" />
			<span class="hidden md:inline">Inspetor</span>
		</button>
	</div>
</footer>
