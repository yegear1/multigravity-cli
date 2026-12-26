<script lang="ts">
	import { Switch } from 'bits-ui';
	import FolderPlus from '@lucide/svelte/icons/folder-plus';
	import Leaf from '@lucide/svelte/icons/leaf';
	import Network from '@lucide/svelte/icons/network';
	import Plus from '@lucide/svelte/icons/plus';
	import Terminal from '@lucide/svelte/icons/terminal';
	import UserPlus from '@lucide/svelte/icons/user-plus';
	import SidebarAccountRow from '$lib/components/SidebarAccountRow.svelte';
	import StatusDot from '$lib/components/StatusDot.svelte';
	import { getFleet } from '$lib/state/fleet.svelte';
	import { formatPct } from '$lib/utils/format';

	const fleet = getFleet();
</script>

<aside
	aria-label="Navegação lateral"
	class="flex w-72 shrink-0 flex-col border-r border-border bg-sidebar h-full min-h-0"
>
	<!-- Deck Switcher & Pool Header -->
	<div class="border-b border-border p-3 space-y-2">
		<div class="flex items-center justify-between gap-2">
			<span class="truncate text-xs font-semibold uppercase tracking-wide text-muted-foreground">
				{fleet.activeDeck.name}
			</span>
			<span
				class="rounded-full bg-card border border-border px-2 py-1 text-xs font-mono tabular-nums text-foreground"
			>
				{fleet.hubs.length} GUI · {fleet.activeSessions.length} CLI
			</span>
		</div>
		<div class="flex items-center justify-between text-xs">
			<span class="text-muted-foreground">Cota média do pool</span>
			<span class="font-mono font-semibold tabular-nums text-foreground">
				{formatPct(fleet.poolQuotaAvg)}
			</span>
		</div>
		<button
			type="button"
			data-testid="sidebar-swarm-toggle"
			aria-pressed={fleet.swarmOpen}
			onclick={() => (fleet.swarmOpen = !fleet.swarmOpen)}
			class="flex w-full items-center justify-between gap-2 rounded-md border px-2 py-1 text-xs font-medium tactile-press {fleet.swarmOpen
				? 'border-primary bg-selected text-foreground'
				: 'border-border bg-card text-muted-foreground hover:bg-hover hover:text-foreground'}"
		>
			<span class="inline-flex items-center gap-2">
				<Network class="size-3" aria-hidden="true" />
				<span>Swarm</span>
			</span>
			<span class="font-mono text-xs">{fleet.swarmOpen ? 'ativo' : 'abrir'}</span>
		</button>
	</div>

	<div class="flex-1 overflow-y-auto p-3 space-y-5 min-h-0">
		<!-- Projects / Worktrees Tree -->
		<section class="space-y-2">
			<div class="flex items-center justify-between">
				<h2 class="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
					Projetos
				</h2>
				<button
					type="button"
					onclick={() => void fleet.addProjectFolder()}
					class="inline-flex items-center gap-1 rounded-md border border-border bg-card px-2 py-1 text-xs font-medium text-foreground hover:bg-hover tactile-press"
				>
					<FolderPlus class="size-3" aria-hidden="true" />
					<span>Projeto</span>
				</button>
			</div>

			{#if fleet.projectGroups.length === 0}
				<div
					class="rounded-md border border-dashed border-border p-3 text-xs text-muted-foreground"
				>
					Nenhum projeto aberto. Clique em <span class="font-medium text-foreground">+ Projeto</span
					> para iniciar.
				</div>
			{:else}
				<div class="space-y-2">
					{#each fleet.projectGroups as group (group.id)}
						<div class="rounded-md border border-border bg-card p-2 space-y-2">
							<div class="flex items-center justify-between gap-2">
								<div class="flex items-center gap-2 min-w-0">
									<span
										class="size-2 shrink-0 rounded-full"
										style:background={group.color}
										aria-hidden="true"
									></span>
									<span class="truncate text-xs font-semibold text-foreground">{group.name}</span>
									{#if group.attentionCount > 0}
										<span
											class="shrink-0 rounded bg-status-blocked-soft px-1 text-xs font-mono tabular-nums text-status-blocked"
										>
											! {group.attentionCount}
										</span>
									{/if}
								</div>
								<button
									type="button"
									aria-label="Nova sessão agy em {group.name}"
									onclick={() => fleet.openNewSession(group.path)}
									class="grid size-6 shrink-0 place-items-center rounded border border-border text-muted-foreground hover:bg-hover hover:text-foreground tactile-press"
								>
									<Plus class="size-3" aria-hidden="true" />
								</button>
							</div>

							{#if group.sessions.length > 0}
								<div class="space-y-1">
									{#each group.sessions as session (session.id)}
										<button
											type="button"
											onclick={() => fleet.selectSession(session.id, fleet.stageMode === 'focus')}
											class="flex w-full items-center justify-between gap-2 rounded px-2 py-1 text-left text-xs {fleet
												.selectedSession?.id === session.id
												? 'bg-selected text-foreground'
												: 'text-muted-foreground hover:bg-hover hover:text-foreground'}"
										>
											<span class="flex items-center gap-2 min-w-0">
												<StatusDot
													state={session.attention_state ??
														(session.status === 'running' ? 'working' : 'idle')}
													compact
												/>
												<Terminal class="size-3 shrink-0" aria-hidden="true" />
												<span class="truncate">{session.label || session.profile}</span>
											</span>
											<span class="shrink-0 font-mono text-xs text-muted-foreground">
												{session.profile}
											</span>
										</button>
									{/each}
								</div>
							{/if}
						</div>
					{/each}
				</div>
			{/if}
		</section>

		<!-- Accounts / Profiles Section -->
		<section class="space-y-2">
			<div class="flex items-center justify-between">
				<h2 class="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
					Contas ({fleet.profiles.length})
				</h2>
				<button
					type="button"
					onclick={() => (fleet.newProfileOpen = true)}
					class="inline-flex items-center gap-1 rounded-md border border-border bg-card px-2 py-1 text-xs font-medium text-foreground hover:bg-hover tactile-press"
				>
					<UserPlus class="size-3" aria-hidden="true" />
					<span>Novo perfil</span>
				</button>
			</div>

			{#if fleet.profiles.length === 0}
				<div
					class="rounded-md border border-dashed border-border p-3 text-xs text-muted-foreground"
				>
					Nenhum perfil encontrado. Crie um perfil <span class="font-mono">auth-only</span> para começar.
				</div>
			{:else}
				<div class="space-y-2">
					{#each fleet.profiles as profile (profile.name)}
						<SidebarAccountRow
							{profile}
							auth={fleet.authMap.get(profile.name)}
							quota={fleet.quotaMap.get(profile.name)}
							hub={fleet.hubMap.get(profile.name)}
							diskSize={fleet.statsMap.get(profile.name)?.size}
							tokens={fleet.historyMap.get(profile.name)?.summary.total_tokens}
							hubLoading={Boolean(fleet.hubLoading[profile.name])}
							hubActive={fleet.stageKind === 'hub' && fleet.activeHub?.profile === profile.name}
							selected={fleet.selectedProfileName === profile.name}
							onselect={(name) => (fleet.selectedProfileName = name)}
							onopenhub={(name) => void fleet.openAntigravityGui(name)}
							onlogin={(name) => void fleet.startLogin(name)}
						/>
					{/each}
				</div>
			{/if}
		</section>
	</div>

	<!-- Sticky Bottom Eco Mode Toggle -->
	<div class="border-t border-border p-3 flex items-center justify-between gap-2 bg-sidebar">
		<div class="flex items-center gap-2 text-xs text-foreground">
			<Leaf
				class="size-4 {fleet.ecoMode ? 'text-status-done' : 'text-muted-foreground'}"
				aria-hidden="true"
			/>
			<div>
				<div class="font-medium leading-tight">Eco Mode</div>
				<div class="text-xs text-muted-foreground">Pausa terminais ocultos</div>
			</div>
		</div>
		<Switch.Root
			checked={fleet.ecoMode}
			onCheckedChange={(val) => fleet.setEcoMode(val)}
			aria-label="Alternar Eco Mode"
			class="switch"
		/>
	</div>
</aside>
