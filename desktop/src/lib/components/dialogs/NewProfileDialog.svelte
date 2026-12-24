<script lang="ts">
	import { Dialog, Switch } from 'bits-ui';
	import UserPlus from '@lucide/svelte/icons/user-plus';
	import X from '@lucide/svelte/icons/x';
	import { getFleet } from '$lib/state/fleet.svelte';

	const fleet = getFleet();
	let name = $state('');
	let authOnly = $state(true);
	let loginNow = $state(true);
	let submitting = $state(false);

	$effect(() => {
		if (fleet.newProfileOpen) {
			name = '';
			authOnly = true;
			loginNow = true;
			submitting = false;
		}
	});

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		const cleaned = name.trim();
		if (!cleaned) return;
		submitting = true;
		await fleet.createProfile(cleaned, authOnly, loginNow);
		submitting = false;
	}
</script>

<Dialog.Root bind:open={fleet.newProfileOpen}>
	<Dialog.Portal>
		<Dialog.Overlay class="mg-dialog-overlay" />
		<Dialog.Content class="mg-dialog-content p-5 space-y-4">
			<div class="flex items-start justify-between gap-2">
				<div>
					<Dialog.Title class="text-base font-semibold text-foreground flex items-center gap-2">
						<UserPlus class="size-4 text-primary" aria-hidden="true" />
						<span>Novo Perfil</span>
					</Dialog.Title>
					<Dialog.Description class="text-xs text-muted-foreground">
						Crie uma conta isolada no pool do MultiGravity.
					</Dialog.Description>
				</div>
				<Dialog.Close
					aria-label="Fechar modal de novo perfil"
					class="grid size-7 place-items-center rounded text-muted-foreground hover:bg-hover hover:text-foreground"
				>
					<X class="size-4" aria-hidden="true" />
				</Dialog.Close>
			</div>

			<form onsubmit={submit} class="space-y-4">
				<div class="space-y-1">
					<label for="new-profile-name" class="text-xs font-medium text-muted-foreground">
						Nome do perfil
					</label>
					<input
						id="new-profile-name"
						type="text"
						bind:value={name}
						required
						placeholder="ex.: conta-trabalho"
						class="w-full rounded-md border border-border bg-card px-3 py-2 text-sm text-foreground placeholder:text-muted-foreground"
					/>
				</div>

				<div
					class="flex items-center justify-between gap-3 rounded-md border border-border bg-card p-3"
				>
					<div class="space-y-1">
						<div class="text-xs font-semibold text-foreground">Modo leve (--auth-only)</div>
						<div class="text-xs text-muted-foreground">
							Compartilha dotfiles/skills e isola apenas credenciais OAuth.
						</div>
					</div>
					<Switch.Root bind:checked={authOnly} aria-label="Modo auth-only" class="switch" />
				</div>

				<div
					class="flex items-center justify-between gap-3 rounded-md border border-border bg-card p-3"
				>
					<div class="space-y-1">
						<div class="text-xs font-semibold text-foreground">Iniciar login OAuth agora</div>
						<div class="text-xs text-muted-foreground">
							Abre o fluxo PKCE no navegador logo após criar.
						</div>
					</div>
					<Switch.Root
						bind:checked={loginNow}
						aria-label="Iniciar login OAuth agora"
						class="switch"
					/>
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
						disabled={!name.trim() || submitting}
						class="rounded-md bg-primary px-3 py-2 text-xs font-medium text-primary-foreground hover:opacity-90 disabled:opacity-50 tactile-press"
					>
						{submitting ? 'Criando…' : 'Criar perfil'}
					</button>
				</div>
			</form>
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
