<script lang="ts">
	import { Dialog } from 'bits-ui';
	import ArrowLeftRight from '@lucide/svelte/icons/arrow-left-right';
	import X from '@lucide/svelte/icons/x';
	import { getFleet } from '$lib/state/fleet.svelte';
	import type { FailoverMode } from '$lib/types';
	import { formatPct } from '$lib/utils/format';

	const fleet = getFleet();
	const isHubFailover = $derived(fleet.failoverHubProfile !== null && !fleet.failoverSessionId);
	const open = $derived(fleet.failoverSessionId !== null || fleet.failoverHubProfile !== null);
	const sourceSession = $derived(
		fleet.failoverSessionId
			? (fleet.sessions.find((s) => s.id === fleet.failoverSessionId) ?? null)
			: null
	);
	const sourceProfile = $derived(
		isHubFailover ? fleet.failoverHubProfile : (sourceSession?.profile ?? null)
	);

	let selectedTarget = $state('');
	let mode = $state<FailoverMode>('handoff');
	let closeSourceHub = $state(false);
	let note = $state('');

	$effect(() => {
		if (!open) return;
		selectedTarget = fleet.failoverCandidates[0]?.profile ?? '';
		mode = 'handoff';
		closeSourceHub = false;
		note = '';
	});

	function close() {
		fleet.failoverSessionId = null;
		fleet.failoverHubProfile = null;
		fleet.failoverHubCwd = undefined;
	}

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		if (!selectedTarget) return;
		if (isHubFailover && fleet.failoverHubProfile) {
			await fleet.switchHubAccount(
				fleet.failoverHubProfile,
				selectedTarget,
				fleet.failoverHubCwd,
				closeSourceHub
			);
			return;
		}
		if (!sourceSession) return;
		await fleet.executeFailover(sourceSession.id, selectedTarget, mode, note);
	}
</script>

<Dialog.Root
	{open}
	onOpenChange={(next) => {
		if (!next) close();
	}}
>
	<Dialog.Portal>
		<Dialog.Overlay class="mg-dialog-overlay" />
		<Dialog.Content class="mg-dialog-content p-5 space-y-4">
			<div class="flex items-start justify-between gap-2">
				<div>
					<Dialog.Title class="text-base font-semibold text-foreground flex items-center gap-2">
						<ArrowLeftRight class="size-4 text-primary" aria-hidden="true" />
						<span>{isHubFailover ? 'Trocar Conta (Antigravity)' : 'Trocar Conta (Failover)'}</span>
					</Dialog.Title>
					<Dialog.Description class="text-xs text-muted-foreground">
						{#if sourceProfile}
							{#if isHubFailover}
								Alternando interface Antigravity de
								<span class="font-mono font-semibold text-foreground">{sourceProfile}</span>
								para outra conta saudável.
							{:else}
								Migrando sessão de
								<span class="font-mono font-semibold text-foreground">{sourceProfile}</span>
								para outra conta saudável.
							{/if}
						{/if}
					</Dialog.Description>
				</div>
				<Dialog.Close
					aria-label="Fechar modal de troca de conta"
					class="grid size-7 place-items-center rounded text-muted-foreground hover:bg-hover hover:text-foreground"
				>
					<X class="size-4" aria-hidden="true" />
				</Dialog.Close>
			</div>

			<form onsubmit={submit} class="space-y-4">
				<div class="space-y-2">
					<div class="text-xs font-medium text-muted-foreground">Conta de destino (ranqueada)</div>
					{#if fleet.failoverCandidates.length === 0}
						<p
							class="rounded-md border border-dashed border-border p-3 text-xs text-muted-foreground"
						>
							Nenhuma conta alternativa disponível no pool.
						</p>
					{:else}
						<div class="max-h-52 overflow-y-auto space-y-1">
							{#each fleet.failoverCandidates as cand (cand.profile)}
								<button
									type="button"
									onclick={() => (selectedTarget = cand.profile)}
									class="flex w-full items-center justify-between gap-2 rounded-md border px-3 py-2 text-left text-xs {selectedTarget ===
									cand.profile
										? 'border-primary bg-selected text-foreground'
										: 'border-border bg-card text-foreground hover:bg-hover'}"
								>
									<div class="min-w-0">
										<div class="font-mono font-semibold truncate">{cand.profile}</div>
										<div class="text-xs text-muted-foreground truncate">
											{cand.email || cand.reason || 'Disponível'}
										</div>
									</div>
									<div class="text-right shrink-0">
										<div
											class="font-mono font-semibold tabular-nums {cand.healthy
												? 'text-status-done'
												: 'text-status-quota'}"
										>
											{formatPct(cand.remaining_pct)}
										</div>
										<div class="text-xs text-muted-foreground">
											{cand.healthy ? 'saudável' : 'baixa'}
										</div>
									</div>
								</button>
							{/each}
						</div>
					{/if}
				</div>

				{#if isHubFailover}
					<div class="space-y-2">
						<div class="text-xs font-medium text-muted-foreground">Comportamento da origem</div>
						<div class="grid grid-cols-2 gap-2">
							<button
								type="button"
								onclick={() => (closeSourceHub = false)}
								class="rounded-md border p-2 text-left text-xs {!closeSourceHub
									? 'border-primary bg-selected text-foreground'
									: 'border-border bg-card text-muted-foreground hover:text-foreground'}"
							>
								<div class="font-semibold text-foreground">Manter aberta</div>
								<div class="text-xs text-muted-foreground">Troca instantânea em abas</div>
							</button>
							<button
								type="button"
								onclick={() => (closeSourceHub = true)}
								class="rounded-md border p-2 text-left text-xs {closeSourceHub
									? 'border-primary bg-selected text-foreground'
									: 'border-border bg-card text-muted-foreground hover:text-foreground'}"
							>
								<div class="font-semibold text-foreground">Fechar origem</div>
								<div class="text-xs text-muted-foreground">Libera memória após abrir</div>
							</button>
						</div>
					</div>
				{:else}
					<div class="space-y-2">
						<div class="text-xs font-medium text-muted-foreground">Modo de transferência</div>
						<div class="grid grid-cols-2 gap-2">
							<button
								type="button"
								onclick={() => (mode = 'handoff')}
								class="rounded-md border p-2 text-left text-xs {mode === 'handoff'
									? 'border-primary bg-selected text-foreground'
									: 'border-border bg-card text-muted-foreground hover:text-foreground'}"
							>
								<div class="font-semibold text-foreground">Context Handoff</div>
								<div class="text-xs text-muted-foreground">Padrão · resumo estruturado</div>
							</button>
							<button
								type="button"
								onclick={() => (mode = 'warm_db')}
								class="rounded-md border p-2 text-left text-xs {mode === 'warm_db'
									? 'border-primary bg-selected text-foreground'
									: 'border-border bg-card text-muted-foreground hover:text-foreground'}"
							>
								<div class="font-semibold text-foreground">Warm Trajectory .db</div>
								<div class="text-xs text-muted-foreground">Copia estado SQLite local</div>
							</button>
						</div>
					</div>

					<div class="space-y-1">
						<label for="failover-note" class="text-xs font-medium text-muted-foreground">
							Nota de handoff (opcional)
						</label>
						<textarea
							id="failover-note"
							bind:value={note}
							rows={2}
							placeholder="Ex.: continuar implementação dos testes e validar build…"
							class="w-full rounded-md border border-border bg-card px-3 py-2 text-xs text-foreground placeholder:text-muted-foreground"
						></textarea>
					</div>
				{/if}

				<div class="flex justify-end gap-2 pt-2 border-t border-border">
					<Dialog.Close
						type="button"
						class="rounded-md border border-border bg-card px-3 py-2 text-xs font-medium text-foreground hover:bg-hover"
					>
						Cancelar
					</Dialog.Close>
					<button
						type="submit"
						disabled={!selectedTarget}
						class="rounded-md bg-primary px-3 py-2 text-xs font-medium text-primary-foreground hover:opacity-90 disabled:opacity-50 tactile-press"
					>
						Trocar para {selectedTarget || 'conta'}
					</button>
				</div>
			</form>
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
