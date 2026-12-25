<script lang="ts">
	import LoaderCircle from '@lucide/svelte/icons/loader-circle';
	import LogIn from '@lucide/svelte/icons/log-in';
	import QuotaBar from '$lib/components/QuotaBar.svelte';
	import type {
		AuthProfileStatus,
		HubInstance,
		ProfileInfo,
		ProfileQuotaSummary
	} from '$lib/types';
	import { formatTokens } from '$lib/utils/format';

	type Props = {
		profile: ProfileInfo;
		auth?: AuthProfileStatus;
		quota?: ProfileQuotaSummary;
		hub?: HubInstance;
		diskSize?: string;
		tokens?: number;
		hubLoading?: boolean;
		hubActive?: boolean;
		selected?: boolean;
		onselect: (name: string) => void;
		onopenhub?: (name: string) => void;
		onlogin: (name: string) => void;
	};

	let {
		profile,
		auth,
		quota,
		hub,
		diskSize,
		tokens,
		hubLoading = false,
		hubActive = false,
		selected = false,
		onselect,
		onopenhub,
		onlogin
	}: Props = $props();

	const authenticated = $derived(auth?.authenticated ?? false);
</script>

<div
	class="rounded-md border p-2 space-y-2 {hubActive || selected
		? 'border-primary bg-selected'
		: 'border-border bg-card'}"
>
	<div class="flex items-center justify-between gap-2 min-w-0">
		<button
			type="button"
			onclick={() => (onopenhub ? onopenhub(profile.name) : onselect(profile.name))}
			class="flex items-center gap-2 min-w-0 flex-1 text-left"
		>
			<span
				class="size-2 shrink-0 rounded-full {hub
					? 'bg-status-done ring-2 ring-status-done-soft'
					: authenticated
						? 'bg-status-done'
						: 'bg-status-idle'}"
				aria-label={hub
					? 'Antigravity aberto na tela'
					: authenticated
						? 'OAuth autenticado'
						: 'Não autenticado'}
			></span>
			<span class="truncate text-xs font-semibold text-foreground">{profile.name}</span>
			{#if profile.type === 'auth-only'}
				<span class="shrink-0 rounded bg-muted px-1 text-xs text-muted-foreground font-mono">
					auth
				</span>
			{/if}
		</button>

		{#if hubLoading}
			<span
				class="inline-flex items-center gap-1 rounded bg-muted px-2 py-1 text-xs text-muted-foreground shrink-0"
			>
				<LoaderCircle class="size-3 animate-spin" aria-hidden="true" />
				<span>Abrindo</span>
			</span>
		{:else if hub}
			<button
				type="button"
				onclick={() => (onopenhub ? onopenhub(profile.name) : onselect(profile.name))}
				class="shrink-0 rounded-full bg-status-done-soft px-2 py-1 text-xs font-medium text-status-done hover:opacity-90 tactile-press"
			>
				Ativo
			</button>
		{:else if !authenticated}
			<button
				type="button"
				onclick={() => onlogin(profile.name)}
				class="inline-flex items-center gap-1 rounded border border-border bg-surface-raised px-2 py-1 text-xs font-medium text-foreground hover:bg-hover tactile-press shrink-0"
			>
				<LogIn class="size-3" aria-hidden="true" />
				<span>Entrar</span>
			</button>
		{:else}
			<button
				type="button"
				onclick={() => (onopenhub ? onopenhub(profile.name) : onselect(profile.name))}
				class="shrink-0 rounded border border-border bg-surface-raised px-2 py-1 text-xs font-medium text-muted-foreground hover:bg-hover hover:text-foreground tactile-press"
			>
				Abrir
			</button>
		{/if}
	</div>

	<div class="space-y-1">
		<QuotaBar label="5h" pct={quota?.fiveHourPct ?? null} />
		<QuotaBar label="7d" pct={quota?.weeklyPct ?? null} />
	</div>

	{#if diskSize || (tokens !== undefined && tokens > 0)}
		<div
			class="flex items-center justify-between gap-2 pt-1 border-t border-border text-[11px] font-mono tabular-nums text-muted-foreground"
		>
			<span class="truncate">
				{tokens !== undefined && tokens > 0 ? `${formatTokens(tokens)} tok` : '— tok'}
			</span>
			<span class="shrink-0">{diskSize || '—'}</span>
		</div>
	{/if}
</div>
