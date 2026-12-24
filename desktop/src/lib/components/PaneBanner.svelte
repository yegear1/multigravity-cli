<script lang="ts">
	import AlertTriangle from '@lucide/svelte/icons/alert-triangle';
	import ArrowLeftRight from '@lucide/svelte/icons/arrow-left-right';
	import ShieldAlert from '@lucide/svelte/icons/shield-alert';
	import type { AgentSession, ProfileQuotaSummary, RouteCandidate } from '$lib/types';
	import { formatPct } from '$lib/utils/format';

	type Props = {
		session: AgentSession;
		quota?: ProfileQuotaSummary;
		bestCandidate: RouteCandidate | null;
		onfailover: (sessionId: string) => void;
	};

	let { session, quota, bestCandidate, onfailover }: Props = $props();

	const isBlocked = $derived(session.attention_state === 'blocked');
	const isQuotaCritical = $derived(
		session.attention_state === 'quota_exhausted' || Boolean(quota?.exhausted || quota?.low)
	);
	const visible = $derived(isBlocked || isQuotaCritical);

	const toneClass = $derived(
		isBlocked
			? 'border-status-blocked bg-status-blocked-soft text-foreground'
			: 'border-status-quota bg-status-quota-soft text-foreground'
	);

	const headline = $derived.by(() => {
		if (isBlocked) {
			return session.attention_reason || 'Sessão aguardando entrada ou confirmação humana.';
		}
		if (quota?.exhausted || session.attention_state === 'quota_exhausted') {
			return `Cota esgotada na conta "${session.profile}".`;
		}
		return `Cota crítica (${formatPct(quota?.effectivePct)}) na conta "${session.profile}".`;
	});
</script>

{#if visible}
	<div
		role="alert"
		class="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-2 text-xs {toneClass}"
	>
		<div class="flex items-center gap-2 min-w-0">
			{#if isBlocked}
				<ShieldAlert class="size-4 shrink-0 text-status-blocked" aria-hidden="true" />
			{:else}
				<AlertTriangle class="size-4 shrink-0 text-status-quota" aria-hidden="true" />
			{/if}
			<span class="truncate font-medium">{headline}</span>
		</div>
		<button
			type="button"
			onclick={() => onfailover(session.id)}
			class="inline-flex items-center gap-1 rounded-md bg-primary px-2 py-1 text-xs font-medium text-primary-foreground hover:opacity-90 tactile-press shrink-0"
		>
			<ArrowLeftRight class="size-3" aria-hidden="true" />
			{#if bestCandidate}
				<span>Continuar na Conta {bestCandidate.profile}</span>
			{:else}
				<span>Trocar Conta</span>
			{/if}
		</button>
	</div>
{/if}
