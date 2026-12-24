<script lang="ts">
	import LogIn from '@lucide/svelte/icons/log-in';
	import QuotaBar from '$lib/components/QuotaBar.svelte';
	import type { AuthProfileStatus, ProfileInfo, ProfileQuotaSummary } from '$lib/types';

	type Props = {
		profile: ProfileInfo;
		auth?: AuthProfileStatus;
		quota?: ProfileQuotaSummary;
		selected?: boolean;
		onselect: (name: string) => void;
		onlogin: (name: string) => void;
	};

	let { profile, auth, quota, selected = false, onselect, onlogin }: Props = $props();

	const authenticated = $derived(auth?.authenticated ?? false);
</script>

<div
	class="rounded-md border p-2 space-y-2 {selected
		? 'border-primary bg-selected'
		: 'border-border bg-card'}"
>
	<div class="flex items-center justify-between gap-2 min-w-0">
		<button
			type="button"
			onclick={() => onselect(profile.name)}
			class="flex items-center gap-2 min-w-0 flex-1 text-left"
		>
			<span
				class="size-2 shrink-0 rounded-full {authenticated ? 'bg-status-done' : 'bg-status-idle'}"
				aria-label={authenticated ? 'OAuth autenticado' : 'Não autenticado'}
			></span>
			<span class="truncate text-xs font-semibold text-foreground">{profile.name}</span>
			{#if profile.type === 'auth-only'}
				<span class="shrink-0 rounded bg-muted px-1 text-xs text-muted-foreground font-mono">
					auth
				</span>
			{/if}
		</button>

		{#if !authenticated}
			<button
				type="button"
				onclick={() => onlogin(profile.name)}
				class="inline-flex items-center gap-1 rounded border border-border bg-surface-raised px-2 py-1 text-xs font-medium text-foreground hover:bg-hover tactile-press shrink-0"
			>
				<LogIn class="size-3" aria-hidden="true" />
				<span>Entrar</span>
			</button>
		{/if}
	</div>

	<div class="space-y-1">
		<QuotaBar label="5h" pct={quota?.fiveHourPct ?? null} />
		<QuotaBar label="7d" pct={quota?.weeklyPct ?? null} />
	</div>
</div>
