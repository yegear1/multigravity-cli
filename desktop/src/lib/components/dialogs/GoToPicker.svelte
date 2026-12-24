<script lang="ts">
	import { Dialog } from 'bits-ui';
	import Folder from '@lucide/svelte/icons/folder';
	import Search from '@lucide/svelte/icons/search';
	import Terminal from '@lucide/svelte/icons/terminal';
	import User from '@lucide/svelte/icons/user';
	import StatusDot from '$lib/components/StatusDot.svelte';
	import { resolveSessionAttention } from '$lib/state/fleet';
	import { getFleet } from '$lib/state/fleet.svelte';
	import type { AttentionState } from '$lib/types';
	import { pathBasename } from '$lib/utils/format';

	type FilterKey = 'a' | 'b' | 'q' | 'w' | 'i' | 'd';
	const filters: { key: FilterKey; label: string; state?: AttentionState }[] = [
		{ key: 'a', label: 'Tudo' },
		{ key: 'b', label: 'Aguardando', state: 'blocked' },
		{ key: 'q', label: 'Sem cota', state: 'quota_exhausted' },
		{ key: 'w', label: 'Trabalhando', state: 'working' },
		{ key: 'd', label: 'Concluído', state: 'done' },
		{ key: 'i', label: 'Ocioso', state: 'idle' }
	];

	const fleet = getFleet();
	let query = $state('');
	let activeFilter = $state<FilterKey>('a');

	const targetState = $derived(filters.find((f) => f.key === activeFilter)?.state);

	const matchingSessions = $derived(
		fleet.sessions.filter((s) => {
			const st = resolveSessionAttention(s, fleet.quotaMap);
			if (targetState && st !== targetState) return false;
			if (!query.trim()) return true;
			const q = query.toLowerCase();
			return (
				s.profile.toLowerCase().includes(q) ||
				(s.label ?? '').toLowerCase().includes(q) ||
				s.cwd.toLowerCase().includes(q)
			);
		})
	);

	const matchingProfiles = $derived(
		activeFilter !== 'a'
			? []
			: fleet.profiles.filter((p) => {
					if (!query.trim()) return true;
					const q = query.toLowerCase();
					return p.name.toLowerCase().includes(q) || (p.email ?? '').toLowerCase().includes(q);
				})
	);

	const matchingProjects = $derived(
		activeFilter !== 'a'
			? []
			: fleet.projectGroups.filter((g) => {
					if (!query.trim()) return true;
					return g.name.toLowerCase().includes(query.toLowerCase());
				})
	);

	function handleFilterKey(e: KeyboardEvent) {
		if (query.trim().length > 0 || e.ctrlKey || e.metaKey || e.altKey) return;
		const key = e.key.toLowerCase() as FilterKey;
		if (filters.some((f) => f.key === key)) {
			e.preventDefault();
			activeFilter = key;
		}
	}

	$effect(() => {
		if (fleet.goToOpen) {
			query = '';
			activeFilter = 'a';
		}
	});
</script>

<Dialog.Root bind:open={fleet.goToOpen}>
	<Dialog.Portal>
		<Dialog.Overlay class="mg-dialog-overlay" />
		<Dialog.Content class="mg-dialog-content overflow-hidden">
			<div class="flex items-center gap-2 border-b border-border px-4 py-3">
				<Search class="size-4 text-muted-foreground shrink-0" aria-hidden="true" />
				<input
					type="text"
					bind:value={query}
					onkeydown={handleFilterKey}
					placeholder="Buscar sessões, contas ou projetos…"
					class="flex-1 bg-transparent text-sm text-foreground outline-none placeholder:text-muted-foreground"
				/>
			</div>

			<div class="flex flex-wrap items-center gap-1 border-b border-border px-3 py-2 bg-sidebar">
				{#each filters as f (f.key)}
					<button
						type="button"
						onclick={() => (activeFilter = f.key)}
						class="inline-flex items-center gap-1 rounded px-2 py-1 text-xs {activeFilter === f.key
							? 'bg-selected text-foreground font-medium'
							: 'text-muted-foreground hover:text-foreground'}"
					>
						<kbd class="rounded bg-card border border-border px-1 font-mono text-xs">{f.key}</kbd>
						<span>{f.label}</span>
					</button>
				{/each}
			</div>

			<div class="max-h-80 overflow-y-auto p-2 space-y-3">
				{#if matchingSessions.length > 0}
					<div class="space-y-1">
						<div class="px-2 text-xs font-semibold uppercase text-muted-foreground">Sessões</div>
						{#each matchingSessions as s (s.id)}
							<button
								type="button"
								onclick={() => {
									fleet.selectSession(s.id, true);
									fleet.goToOpen = false;
								}}
								class="flex w-full items-center justify-between gap-2 rounded-md px-2 py-2 text-left text-xs hover:bg-hover"
							>
								<span class="flex items-center gap-2 min-w-0">
									<StatusDot state={resolveSessionAttention(s, fleet.quotaMap)} compact />
									<Terminal class="size-3 shrink-0 text-muted-foreground" aria-hidden="true" />
									<span class="truncate font-medium text-foreground">
										{s.label || pathBasename(s.cwd)}
									</span>
								</span>
								<span class="font-mono text-muted-foreground">{s.profile}</span>
							</button>
						{/each}
					</div>
				{/if}

				{#if matchingProfiles.length > 0}
					<div class="space-y-1">
						<div class="px-2 text-xs font-semibold uppercase text-muted-foreground">Contas</div>
						{#each matchingProfiles as p (p.name)}
							<button
								type="button"
								onclick={() => {
									fleet.selectedProfileName = p.name;
									fleet.inspectorOpen = true;
									fleet.goToOpen = false;
								}}
								class="flex w-full items-center justify-between gap-2 rounded-md px-2 py-2 text-left text-xs hover:bg-hover"
							>
								<span class="flex items-center gap-2 min-w-0">
									<User class="size-3 shrink-0 text-muted-foreground" aria-hidden="true" />
									<span class="font-mono font-medium text-foreground">{p.name}</span>
								</span>
								<span class="text-muted-foreground truncate">{p.email || p.type}</span>
							</button>
						{/each}
					</div>
				{/if}

				{#if matchingProjects.length > 0}
					<div class="space-y-1">
						<div class="px-2 text-xs font-semibold uppercase text-muted-foreground">Projetos</div>
						{#each matchingProjects as g (g.id)}
							<button
								type="button"
								onclick={() => {
									fleet.openNewSession(g.path);
									fleet.goToOpen = false;
								}}
								class="flex w-full items-center justify-between gap-2 rounded-md px-2 py-2 text-left text-xs hover:bg-hover"
							>
								<span class="flex items-center gap-2 min-w-0">
									<Folder class="size-3 shrink-0 text-muted-foreground" aria-hidden="true" />
									<span class="font-medium text-foreground truncate">{g.name}</span>
								</span>
								<span class="text-xs text-muted-foreground">+ Nova sessão</span>
							</button>
						{/each}
					</div>
				{/if}

				{#if matchingSessions.length === 0 && matchingProfiles.length === 0 && matchingProjects.length === 0}
					<div class="p-6 text-center text-xs text-muted-foreground">
						Nenhum resultado para "{query}".
					</div>
				{/if}
			</div>
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
