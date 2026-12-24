<script lang="ts">
	import { Dialog } from 'bits-ui';
	import Bell from '@lucide/svelte/icons/bell';
	import StatusDot from '$lib/components/StatusDot.svelte';
	import { getFleet } from '$lib/state/fleet.svelte';

	const fleet = getFleet();
	const summary = $derived(fleet.awaySummary);
</script>

<Dialog.Root
	open={summary !== null}
	onOpenChange={(next) => {
		if (!next) fleet.awaySummary = null;
	}}
>
	<Dialog.Portal>
		<Dialog.Overlay class="mg-dialog-overlay" />
		<Dialog.Content class="mg-dialog-content p-5 space-y-4">
			<div>
				<Dialog.Title class="text-base font-semibold text-foreground flex items-center gap-2">
					<Bell class="size-4 text-primary" aria-hidden="true" />
					<span>Bem-vindo de volta</span>
				</Dialog.Title>
				{#if summary}
					<Dialog.Description class="text-xs text-muted-foreground">
						Enquanto você esteve ausente ({summary.awayMinutes} min), ocorreram atualizações nas sessões.
					</Dialog.Description>
				{/if}
			</div>

			{#if summary}
				<div class="grid grid-cols-3 gap-2 text-center">
					<div class="rounded-md border border-border bg-card p-2">
						<div class="text-lg font-mono font-semibold tabular-nums text-status-blocked">
							{summary.blockedCount}
						</div>
						<div class="text-xs text-muted-foreground">aguardando</div>
					</div>
					<div class="rounded-md border border-border bg-card p-2">
						<div class="text-lg font-mono font-semibold tabular-nums text-status-quota">
							{summary.quotaCount}
						</div>
						<div class="text-xs text-muted-foreground">sem cota</div>
					</div>
					<div class="rounded-md border border-border bg-card p-2">
						<div class="text-lg font-mono font-semibold tabular-nums text-status-done">
							{summary.doneCount}
						</div>
						<div class="text-xs text-muted-foreground">concluídas</div>
					</div>
				</div>

				<div class="max-h-52 overflow-y-auto space-y-1">
					{#each summary.items as item (item.sessionId)}
						<button
							type="button"
							onclick={() => {
								fleet.selectSession(item.sessionId, true);
								fleet.awaySummary = null;
							}}
							class="flex w-full items-center justify-between gap-2 rounded-md border border-border bg-card px-3 py-2 text-left text-xs hover:bg-hover"
						>
							<span class="flex items-center gap-2 min-w-0">
								<StatusDot state={item.state} compact />
								<span class="truncate font-medium text-foreground">{item.label}</span>
							</span>
							<span class="font-mono text-muted-foreground">{item.profile}</span>
						</button>
					{/each}
				</div>
			{/if}

			<div class="flex justify-end pt-2 border-t border-border">
				<Dialog.Close
					type="button"
					class="rounded-md bg-primary px-3 py-2 text-xs font-medium text-primary-foreground hover:opacity-90 tactile-press"
				>
					Continuar
				</Dialog.Close>
			</div>
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
