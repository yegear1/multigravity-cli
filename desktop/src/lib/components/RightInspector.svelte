<script lang="ts">
	import AppWindow from '@lucide/svelte/icons/app-window';
	import ArrowLeftRight from '@lucide/svelte/icons/arrow-left-right';
	import ExternalLink from '@lucide/svelte/icons/external-link';
	import Laptop from '@lucide/svelte/icons/laptop';
	import RotateCw from '@lucide/svelte/icons/rotate-cw';
	import Sparkles from '@lucide/svelte/icons/sparkles';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import Wrench from '@lucide/svelte/icons/wrench';
	import QuotaBar from '$lib/components/QuotaBar.svelte';
	import StatusDot from '$lib/components/StatusDot.svelte';
	import { openExternalUrl } from '$lib/api/runtime';
	import { resolveHubAttention, resolveSessionAttention } from '$lib/state/fleet';
	import { getFleet } from '$lib/state/fleet.svelte';
	import {
		formatPct,
		formatRam,
		formatResetTimer,
		formatTokens,
		shortPath
	} from '$lib/utils/format';

	const fleet = getFleet();
	const session = $derived(fleet.selectedSession);
	const profile = $derived(fleet.selectedProfile);
	const quota = $derived(profile ? fleet.quotaMap.get(profile.name) : undefined);
	const profileStat = $derived(profile ? fleet.statsMap.get(profile.name) : undefined);
	const profileHistory = $derived(profile ? fleet.historyMap.get(profile.name) : undefined);
	const profileHub = $derived(profile ? fleet.hubMap.get(profile.name) : undefined);
	const hubFocused = $derived(fleet.stageKind === 'hub' && Boolean(profileHub));
</script>

<aside
	aria-label="Inspetor de telemetria"
	class="flex w-72 shrink-0 flex-col border-l border-border bg-sidebar h-full min-h-0 overflow-y-auto p-3 space-y-4"
>
	<div class="flex items-center justify-between border-b border-border pb-2">
		<h2 class="text-xs font-semibold uppercase tracking-wide text-muted-foreground">Inspetor</h2>
		{#if hubFocused}
			<StatusDot state={resolveHubAttention(quota)} compact />
		{:else if session}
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
					<div class="text-xs text-muted-foreground font-mono tabular-nums">
						Reset 5h: {formatResetTimer(quota?.reset5h)}
					</div>
				</div>
				<div class="space-y-1">
					<QuotaBar label="7d" pct={quota?.weeklyPct ?? null} />
					<div class="text-xs text-muted-foreground font-mono tabular-nums">
						Reset 7d: {formatResetTimer(quota?.resetWeekly)}
					</div>
				</div>
			</div>
		</section>
	{/if}

	{#if profileHub && fleet.stageKind === 'hub'}
		<section class="rounded-md border border-border bg-card p-3 space-y-2 text-xs">
			<div class="font-semibold text-foreground">Instância Antigravity</div>
			<dl class="space-y-2">
				<div class="flex justify-between gap-2">
					<dt class="text-muted-foreground">Porta</dt>
					<dd class="font-mono tabular-nums text-foreground">{profileHub.port}</dd>
				</div>
				<div class="flex justify-between gap-2">
					<dt class="text-muted-foreground">Embed</dt>
					<dd class="font-mono tabular-nums text-foreground">{profileHub.embed_port}</dd>
				</div>
				<div class="flex justify-between gap-2">
					<dt class="text-muted-foreground">PID</dt>
					<dd class="font-mono tabular-nums text-foreground">{profileHub.pid || '—'}</dd>
				</div>
				<div class="flex justify-between gap-2">
					<dt class="text-muted-foreground">RAM</dt>
					<dd class="font-mono tabular-nums text-foreground">{formatRam(profileHub.ram_mb)}</dd>
				</div>
				<div class="flex justify-between gap-2">
					<dt class="text-muted-foreground">CPU</dt>
					<dd class="font-mono tabular-nums text-foreground">{formatPct(profileHub.cpu_pct)}</dd>
				</div>
				{#if profileHub.cwd}
					<div class="space-y-1 pt-1 border-t border-border">
						<dt class="text-muted-foreground">Diretório</dt>
						<dd class="font-mono text-xs text-foreground break-all">
							{shortPath(profileHub.cwd, 48)}
						</dd>
					</div>
				{/if}
			</dl>
		</section>
	{:else if session}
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

	{#if profileStat || (profileHistory && profileHistory.summary.samples > 0)}
		<section class="rounded-md border border-border bg-card p-3 space-y-2 text-xs">
			<div class="font-semibold text-foreground">Armazenamento &amp; Uso</div>
			<dl class="space-y-2">
				{#if profileStat}
					<div class="flex justify-between gap-2">
						<dt class="text-muted-foreground">Disco</dt>
						<dd class="font-mono tabular-nums text-foreground">{profileStat.size || '—'}</dd>
					</div>
					<div class="flex justify-between gap-2">
						<dt class="text-muted-foreground">Extensões</dt>
						<dd class="font-mono tabular-nums text-foreground">{profileStat.extension_count}</dd>
					</div>
				{/if}
				{#if profileHistory && profileHistory.summary.samples > 0}
					<div class="flex justify-between gap-2">
						<dt class="text-muted-foreground">Tokens (30d)</dt>
						<dd class="font-mono tabular-nums text-foreground">
							{formatTokens(profileHistory.summary.total_tokens)}
						</dd>
					</div>
					<div class="flex justify-between gap-2">
						<dt class="text-muted-foreground">Amostras</dt>
						<dd class="font-mono tabular-nums text-foreground">{profileHistory.summary.samples}</dd>
					</div>
				{/if}
			</dl>
		</section>
	{/if}

	<section class="space-y-2">
		<div class="text-xs font-semibold uppercase tracking-wide text-muted-foreground">Ações</div>
		<div class="flex flex-col gap-2">
			{#if profileHub && fleet.stageKind === 'hub'}
				<button
					type="button"
					onclick={() => void fleet.openHubFailover(profileHub.profile, profileHub.cwd)}
					class="flex items-center gap-2 rounded-md bg-primary px-3 py-2 text-xs font-medium text-primary-foreground hover:opacity-90 tactile-press"
				>
					<ArrowLeftRight class="size-4" aria-hidden="true" />
					<span>Trocar Conta</span>
				</button>
			{:else if session}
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
					onclick={() => void fleet.openAntigravityGui(profile.name)}
					class="flex items-center gap-2 rounded-md border border-border bg-card px-3 py-2 text-xs font-medium text-foreground hover:bg-hover tactile-press"
				>
					<Sparkles class="size-4" aria-hidden="true" />
					<span>Abrir na tela (Antigravity)</span>
				</button>
				{#if profileHub}
					<button
						type="button"
						onclick={() => void openExternalUrl(profileHub.url)}
						class="flex items-center gap-2 rounded-md border border-border bg-card px-3 py-2 text-xs font-medium text-foreground hover:bg-hover tactile-press"
					>
						<ExternalLink class="size-4" aria-hidden="true" />
						<span>Abrir no navegador</span>
					</button>
					<button
						type="button"
						onclick={() => void fleet.popoutHub(profileHub)}
						class="flex items-center gap-2 rounded-md border border-border bg-card px-3 py-2 text-xs font-medium text-foreground hover:bg-hover tactile-press"
					>
						<AppWindow class="size-4" aria-hidden="true" />
						<span>Destacar Antigravity</span>
					</button>
				{/if}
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
					onclick={() => (fleet.toolbeltOpen = true)}
					class="flex items-center gap-2 rounded-md border border-border bg-card px-3 py-2 text-xs font-medium text-foreground hover:bg-hover tactile-press"
				>
					<Wrench class="size-4" aria-hidden="true" />
					<span>Toolbelt (Skills/MCP)</span>
				</button>
			{/if}

			{#if profileHub && fleet.stageKind === 'hub'}
				<button
					type="button"
					onclick={() => void fleet.closeAntigravityGui(profileHub.profile)}
					class="flex items-center gap-2 rounded-md border border-status-blocked bg-status-blocked-soft px-3 py-2 text-xs font-medium text-status-blocked hover:opacity-90 tactile-press"
				>
					<Trash2 class="size-4" aria-hidden="true" />
					<span>Fechar instância</span>
				</button>
			{:else if session}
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
