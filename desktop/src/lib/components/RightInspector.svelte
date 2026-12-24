<script lang="ts">
	import ArrowLeftRight from '@lucide/svelte/icons/arrow-left-right';
	import ExternalLink from '@lucide/svelte/icons/external-link';
	import Laptop from '@lucide/svelte/icons/laptop';
	import RotateCw from '@lucide/svelte/icons/rotate-cw';
	import Terminal from '@lucide/svelte/icons/terminal';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import QuotaBar from '$lib/components/QuotaBar.svelte';
	import StatusDot from '$lib/components/StatusDot.svelte';
	import { resolveSessionAttention } from '$lib/state/fleet';
	import { getFleet } from '$lib/state/fleet.svelte';
	import { formatPct, formatRam, formatResetTimer, shortPath } from '$lib/utils/format';

	const fleet = getFleet();
	const session = $derived(fleet.selectedSession);
	const profile = $derived(fleet.selectedProfile);
	const quota = $derived(profile ? fleet.quotaMap.get(profile.name) : undefined);
</script>

<aside
	aria-label="Inspetor de telemetria"
	class="flex w-72 shrink-0 flex-col border-l border-border bg-sidebar h-full min-h-0 overflow-y-auto p-3 space-y-4"
>
	<div class="flex items-center justify-between border-b border-border pb-2">
		<h2 class="text-xs font-semibold uppercase tracking-wide text-muted-foreground">Inspetor</h2>
		{#if session}
			<StatusDot state={resolveSessionAttention(session, fleet.quotaMap)} showLabel />
		{/if}
	</div>

	{#if profile}
		<section class="rounded-md border border-border bg-card p-3 space-y-3">
			<div class="space-y-1">
				<div class="text-sm font-semibold text-foreground truncate">{profile.name}</div>
				<div class="text-xs text-muted-foreground truncate">
					{profile.email || `Perfil ${profile.type}`}
				</div>
			</div>

			<div class="space-y-2">
				<div class="space-y-1">
					<QuotaBar label="5h" pct={quota?.fiveHourPct ?? null} />
					<div class="text-xs text-muted-foreground font-mono">
						Reset 5h: {formatResetTimer(quota?.reset5h)}
					</div>
				</div>
				<div class="space-y-1">
					<QuotaBar label="7d" pct={quota?.weeklyPct ?? null} />
					<div class="text-xs text-muted-foreground font-mono">
						Reset 7d: {formatResetTimer(quota?.resetWeekly)}
					</div>
				</div>
			</div>
		</section>
	{/if}

	{#if session}
		<section class="rounded-md border border-border bg-card p-3 space-y-2 text-xs">
			<div class="font-semibold text-foreground">Telemetria da Sessão</div>
			<dl class="space-y-2">
				<div class="flex justify-between gap-2">
					<dt class="text-muted-foreground">RAM</dt>
					<dd class="font-mono tabular-nums text-foreground">{formatRam(session.ram_mb)}</dd>
				</div>
				<div class="flex justify-between gap-2">
					<dt class="text-muted-foreground">CPU</dt>
					<dd class="font-mono tabular-nums text-foreground">{formatPct(session.cpu_pct)}</dd>
				</div>
				<div class="flex justify-between gap-2">
					<dt class="text-muted-foreground">PID</dt>
					<dd class="font-mono tabular-nums text-foreground">{session.pid || '—'}</dd>
				</div>
				<div class="flex justify-between gap-2">
					<dt class="text-muted-foreground">Conversa</dt>
					<dd class="font-mono truncate text-foreground">{session.conversation_id || '—'}</dd>
				</div>
				<div class="space-y-1 pt-1 border-t border-border">
					<dt class="text-muted-foreground">Worktree / CWD</dt>
					<dd class="font-mono text-xs text-foreground break-all">
						{shortPath(session.cwd, 48)}
					</dd>
				</div>
			</dl>
		</section>
	{/if}

	<section class="space-y-2">
		<div class="text-xs font-semibold uppercase tracking-wide text-muted-foreground">Ações</div>
		<div class="flex flex-col gap-2">
			{#if session}
				<button
					type="button"
					onclick={() => void fleet.openFailover(session.id)}
					class="flex items-center gap-2 rounded-md bg-primary px-3 py-2 text-xs font-medium text-primary-foreground hover:opacity-90 tactile-press"
				>
					<ArrowLeftRight class="size-4" aria-hidden="true" />
					<span>Trocar Conta</span>
				</button>
			{/if}
			{#if profile}
				<button
					type="button"
					onclick={() => void fleet.launchIde(profile.name)}
					class="flex items-center gap-2 rounded-md border border-border bg-card px-3 py-2 text-xs font-medium text-foreground hover:bg-hover tactile-press"
				>
					<Laptop class="size-4" aria-hidden="true" />
					<span>Abrir no Antigravity IDE</span>
				</button>
				<button
					type="button"
					onclick={() => void fleet.openHub(profile.name)}
					class="flex items-center gap-2 rounded-md border border-border bg-card px-3 py-2 text-xs font-medium text-foreground hover:bg-hover tactile-press"
				>
					<Terminal class="size-4" aria-hidden="true" />
					<span>Abrir agy --hub</span>
				</button>
			{/if}
			{#if session}
				<button
					type="button"
					onclick={() => void fleet.restartSession(session)}
					class="flex items-center gap-2 rounded-md border border-border bg-card px-3 py-2 text-xs font-medium text-foreground hover:bg-hover tactile-press"
				>
					<RotateCw class="size-4" aria-hidden="true" />
					<span>Reiniciar</span>
				</button>
				<button
					type="button"
					onclick={() => void fleet.popoutSession(session)}
					class="flex items-center gap-2 rounded-md border border-border bg-card px-3 py-2 text-xs font-medium text-foreground hover:bg-hover tactile-press"
				>
					<ExternalLink class="size-4" aria-hidden="true" />
					<span>Destacar</span>
				</button>
				<button
					type="button"
					onclick={() => void fleet.closeSession(session.id)}
					class="flex items-center gap-2 rounded-md border border-status-blocked bg-status-blocked-soft px-3 py-2 text-xs font-medium text-status-blocked hover:opacity-90 tactile-press"
				>
					<Trash2 class="size-4" aria-hidden="true" />
					<span>Encerrar</span>
				</button>
			{/if}
		</div>
	</section>
</aside>
