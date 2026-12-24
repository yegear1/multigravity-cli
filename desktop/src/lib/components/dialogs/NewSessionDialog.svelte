<script lang="ts">
	import { Dialog, Select } from 'bits-ui';
	import FolderOpen from '@lucide/svelte/icons/folder-open';
	import ChevronDown from '@lucide/svelte/icons/chevron-down';
	import Terminal from '@lucide/svelte/icons/terminal';
	import X from '@lucide/svelte/icons/x';
	import { pickFolder } from '$lib/api/runtime';
	import { pickBestHealthyProfile } from '$lib/state/fleet';
	import { getFleet } from '$lib/state/fleet.svelte';
	import { formatPct } from '$lib/utils/format';

	const fleet = getFleet();
	let cwd = $state('');
	let profile = $state('');
	let label = $state('');
	let extraArgs = $state('');
	let submitting = $state(false);

	$effect(() => {
		if (!fleet.newSessionOpen) return;
		cwd = fleet.newSessionDefaultCwd || fleet.projectGroups[0]?.path || '';
		profile = pickBestHealthyProfile(fleet.profiles, fleet.quotaMap);
		label = '';
		extraArgs = '';
		submitting = false;
	});

	async function browseFolder() {
		const picked = await pickFolder();
		if (picked) cwd = picked;
	}

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		if (!profile) return;
		submitting = true;
		const args = extraArgs.trim() ? extraArgs.trim().split(/\s+/) : [];
		await fleet.createSession({ profile, cwd: cwd.trim(), label: label.trim(), args });
		submitting = false;
	}
</script>

<Dialog.Root bind:open={fleet.newSessionOpen}>
	<Dialog.Portal>
		<Dialog.Overlay class="mg-dialog-overlay" />
		<Dialog.Content class="mg-dialog-content p-5 space-y-4">
			<div class="flex items-start justify-between gap-2">
				<div>
					<Dialog.Title class="text-base font-semibold text-foreground flex items-center gap-2">
						<Terminal class="size-4 text-primary" aria-hidden="true" />
						<span>Nova Sessão agy</span>
					</Dialog.Title>
					<Dialog.Description class="text-xs text-muted-foreground">
						A conta mais saudável com maior cota disponível é pré-selecionada.
					</Dialog.Description>
				</div>
				<Dialog.Close
					aria-label="Fechar modal de nova sessão"
					class="grid size-7 place-items-center rounded text-muted-foreground hover:bg-hover hover:text-foreground"
				>
					<X class="size-4" aria-hidden="true" />
				</Dialog.Close>
			</div>

			<form onsubmit={submit} class="space-y-4">
				<div class="space-y-1">
					<label for="new-session-cwd" class="text-xs font-medium text-muted-foreground">
						Diretório do projeto / worktree
					</label>
					<div class="flex gap-2">
						<input
							id="new-session-cwd"
							type="text"
							bind:value={cwd}
							placeholder="/caminho/do/repositorio"
							class="flex-1 rounded-md border border-border bg-card px-3 py-2 text-xs font-mono text-foreground placeholder:text-muted-foreground"
						/>
						<button
							type="button"
							onclick={() => void browseFolder()}
							class="inline-flex items-center gap-1 rounded-md border border-border bg-surface-raised px-3 py-2 text-xs font-medium text-foreground hover:bg-hover tactile-press"
						>
							<FolderOpen class="size-4" aria-hidden="true" />
							<span>Pasta</span>
						</button>
					</div>
				</div>

				<div class="space-y-1">
					<span class="text-xs font-medium text-muted-foreground">Conta</span>
					<Select.Root type="single" bind:value={profile}>
						<Select.Trigger
							aria-label="Selecionar conta"
							class="flex w-full items-center justify-between rounded-md border border-border bg-card px-3 py-2 text-xs text-foreground"
						>
							<span class="font-mono">
								{profile || 'Selecione uma conta'}
								{#if profile}
									({formatPct(fleet.quotaMap.get(profile)?.effectivePct)})
								{/if}
							</span>
							<ChevronDown class="size-4 text-muted-foreground" aria-hidden="true" />
						</Select.Trigger>
						<Select.Portal>
							<Select.Content class="mg-popover-content max-h-56 overflow-y-auto p-1">
								{#each fleet.profiles as p (p.name)}
									<Select.Item
										value={p.name}
										label={p.name}
										class="flex cursor-pointer items-center justify-between rounded px-2 py-2 text-xs text-foreground data-[highlighted]:bg-hover"
									>
										<span class="font-mono font-medium">{p.name}</span>
										<span class="font-mono tabular-nums text-muted-foreground">
											{formatPct(fleet.quotaMap.get(p.name)?.effectivePct)}
										</span>
									</Select.Item>
								{/each}
							</Select.Content>
						</Select.Portal>
					</Select.Root>
				</div>

				<div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
					<div class="space-y-1">
						<label for="new-session-label" class="text-xs font-medium text-muted-foreground">
							Rótulo (opcional)
						</label>
						<input
							id="new-session-label"
							type="text"
							bind:value={label}
							placeholder="ex.: refactor-auth"
							class="w-full rounded-md border border-border bg-card px-3 py-2 text-xs text-foreground placeholder:text-muted-foreground"
						/>
					</div>
					<div class="space-y-1">
						<label for="new-session-args" class="text-xs font-medium text-muted-foreground">
							Argumentos extras
						</label>
						<input
							id="new-session-args"
							type="text"
							bind:value={extraArgs}
							placeholder="ex.: --resume"
							class="w-full rounded-md border border-border bg-card px-3 py-2 text-xs font-mono text-foreground placeholder:text-muted-foreground"
						/>
					</div>
				</div>

				<div class="flex justify-end gap-2 pt-2 border-t border-border">
					<Dialog.Close
						type="button"
						class="rounded-md border border-border bg-card px-3 py-2 text-xs font-medium text-foreground hover:bg-hover"
					>
						Cancelar
					</Dialog.Close>
					<button
						type="submit"
						disabled={!profile || submitting}
						class="rounded-md bg-primary px-3 py-2 text-xs font-medium text-primary-foreground hover:opacity-90 disabled:opacity-50 tactile-press"
					>
						{submitting ? 'Iniciando…' : 'Iniciar agy'}
					</button>
				</div>
			</form>
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
