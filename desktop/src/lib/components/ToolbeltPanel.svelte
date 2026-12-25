<script lang="ts">
	import AlertTriangle from '@lucide/svelte/icons/alert-triangle';
	import CheckCircle2 from '@lucide/svelte/icons/check-circle-2';
	import RefreshCw from '@lucide/svelte/icons/refresh-cw';
	import Search from '@lucide/svelte/icons/search';
	import Wrench from '@lucide/svelte/icons/wrench';
	import X from '@lucide/svelte/icons/x';
	import XCircle from '@lucide/svelte/icons/x-circle';
	import { toast } from 'svelte-sonner';
	import { defaultDevLogReporter, formatErrorReason } from '$lib/dev-logs';
	import { getFleet } from '$lib/state/fleet.svelte';
	import type { ProfileToolbelt, ToolbeltItemKind } from '$lib/types';

	const fleet = getFleet();

	let activeTab = $state<ToolbeltItemKind>('skills');
	let search = $state('');
	let targetProfile = $state('');
	let data = $state<ProfileToolbelt | null>(null);
	let loading = $state(false);
	let busyKey = $state<string | null>(null);
	let error = $state<string | null>(null);

	const effectiveProfile = $derived(
		targetProfile || fleet.selectedProfile?.name || fleet.profiles[0]?.name || ''
	);

	const query = $derived(search.trim().toLowerCase());

	const filteredServers = $derived.by(() => {
		const list = data?.servers ?? [];
		if (!query) return list;
		return list.filter((s) =>
			`${s.id ?? ''} ${s.name} ${s.command ?? ''} ${s.url ?? ''}`.toLowerCase().includes(query)
		);
	});

	const filteredSkills = $derived.by(() => {
		const list = data?.skills ?? [];
		if (!query) return list;
		return list.filter((s) =>
			`${s.id ?? ''} ${s.name} ${s.description ?? ''}`.toLowerCase().includes(query)
		);
	});

	const filteredPlugins = $derived.by(() => {
		const list = data?.plugins ?? [];
		if (!query) return list;
		return list.filter((p) => `${p.id ?? ''} ${p.name}`.toLowerCase().includes(query));
	});

	const mcpEnabledCount = $derived((data?.servers ?? []).filter((s) => !s.disabled).length);
	const skillsEnabledCount = $derived((data?.skills ?? []).filter((s) => !s.disabled).length);
	const pluginsEnabledCount = $derived((data?.plugins ?? []).filter((p) => !p.disabled).length);

	const problemChecks = $derived((data?.checks ?? []).filter((c) => c.status !== 'ok'));

	const mcpIsolated = $derived(data?.mcp_mode === 'isolated');
	const skillsIsolated = $derived(data?.skills_mode === 'isolated');

	function reportErr(target: string, title: string, err: unknown) {
		const formatted = formatErrorReason(err);
		defaultDevLogReporter.report(
			'error',
			target,
			`${title}: ${formatted.message}`,
			formatted.fields,
			formatted.traceId
		);
		toast.error(title, { description: String(err) });
	}

	async function loadToolbelt(profileName: string) {
		if (!profileName) {
			data = null;
			return;
		}
		loading = true;
		error = null;
		try {
			data = await fleet.api.getProfileToolbelt(profileName);
		} catch (err) {
			error = String(err);
			reportErr('toolbelt:load', 'Falha ao carregar toolbelt', err);
		} finally {
			loading = false;
		}
	}

	async function toggleItem(kind: ToolbeltItemKind, itemId: string, nextEnabled: boolean) {
		if (!effectiveProfile) return;
		const key = `${kind}:${itemId}`;
		busyKey = key;
		try {
			data = await fleet.api.setToolbeltItem(effectiveProfile, kind, itemId, nextEnabled);
			toast.success(`${itemId} ${nextEnabled ? 'ativado' : 'desativado'} em ${effectiveProfile}`);
		} catch (err) {
			reportErr('toolbelt:toggle', 'Falha ao atualizar item do toolbelt', err);
		} finally {
			busyKey = null;
		}
	}

	async function toggleSharing(resource: 'mcp' | 'skills') {
		if (!effectiveProfile) return;
		busyKey = `share:${resource}`;
		try {
			await fleet.api.setResourceSharing(effectiveProfile, resource, 'toggle');
			await loadToolbelt(effectiveProfile);
		} catch (err) {
			reportErr('toolbelt:sharing', 'Falha ao alternar compartilhamento', err);
		} finally {
			busyKey = null;
		}
	}

	function modeLabel(mode: string | undefined): string {
		if (mode === 'shared') return 'compartilhado';
		if (mode === 'isolated') return 'isolado';
		if (mode === 'standalone') return 'local';
		return 'vazio';
	}

	$effect(() => {
		const prof = fleet.selectedProfile?.name;
		if (prof && !targetProfile) {
			targetProfile = prof;
		}
	});

	$effect(() => {
		const prof = effectiveProfile;
		void fleet.toolbeltVersion;
		void loadToolbelt(prof);
	});
</script>

<aside
	aria-label="Toolbelt da conta"
	class="flex w-96 shrink-0 flex-col border-l border-border bg-card h-full min-h-0"
>
	<div class="flex items-center justify-between border-b border-border px-3 py-2 gap-2">
		<div class="flex items-center gap-2 text-xs font-semibold text-foreground">
			<Wrench class="size-4" aria-hidden="true" />
			<span>Toolbelt</span>
		</div>
		<div class="flex items-center gap-1">
			<button
				type="button"
				aria-label="Atualizar toolbelt"
				onclick={() => void loadToolbelt(effectiveProfile)}
				disabled={loading || !effectiveProfile}
				class="grid size-7 place-items-center rounded text-muted-foreground hover:bg-hover hover:text-foreground disabled:opacity-40 tactile-press"
			>
				<RefreshCw class="size-3 {loading ? 'animate-spin' : ''}" aria-hidden="true" />
			</button>
			<button
				type="button"
				aria-label="Fechar toolbelt"
				onclick={() => (fleet.toolbeltOpen = false)}
				class="grid size-7 place-items-center rounded text-muted-foreground hover:bg-hover hover:text-foreground tactile-press"
			>
				<X class="size-3" aria-hidden="true" />
			</button>
		</div>
	</div>

	<div class="border-b border-border px-3 py-2 space-y-2 text-xs">
		<div class="flex items-center gap-2">
			<label for="toolbelt-profile" class="text-muted-foreground shrink-0">Conta</label>
			<select
				id="toolbelt-profile"
				aria-label="Selecionar conta do toolbelt"
				bind:value={targetProfile}
				class="flex-1 rounded border border-border bg-surface-raised px-2 py-1 text-xs text-foreground"
			>
				{#if fleet.profiles.length === 0}
					<option value="">Nenhum perfil</option>
				{:else}
					{#each fleet.profiles as p (p.name)}
						<option value={p.name}>{p.name}</option>
					{/each}
				{/if}
			</select>
		</div>

		{#if data}
			<div class="grid grid-cols-2 gap-2">
				<button
					type="button"
					disabled={busyKey === 'share:mcp'}
					onclick={() => void toggleSharing('mcp')}
					class="flex items-center justify-between gap-1 rounded border border-border bg-canvas px-2 py-1 text-[11px] hover:bg-hover disabled:opacity-50 tactile-press"
				>
					<span class="font-medium text-foreground">MCP</span>
					<span class={mcpIsolated ? 'text-amber-500' : 'text-status-done'}>
						{modeLabel(data.mcp_mode)}
					</span>
				</button>
				<button
					type="button"
					disabled={busyKey === 'share:skills'}
					onclick={() => void toggleSharing('skills')}
					class="flex items-center justify-between gap-1 rounded border border-border bg-canvas px-2 py-1 text-[11px] hover:bg-hover disabled:opacity-50 tactile-press"
				>
					<span class="font-medium text-foreground">Skills</span>
					<span class={skillsIsolated ? 'text-amber-500' : 'text-status-done'}>
						{modeLabel(data.skills_mode)}
					</span>
				</button>
			</div>
		{/if}
	</div>

	<div class="border-b border-border px-3 py-2 space-y-2">
		<div class="relative">
			<Search
				class="pointer-events-none absolute left-2 top-1/2 size-3 -translate-y-1/2 text-muted-foreground"
				aria-hidden="true"
			/>
			<input
				type="search"
				aria-label="Filtrar ferramentas"
				placeholder="Filtrar MCP, skills ou plugins…"
				bind:value={search}
				class="w-full rounded border border-border bg-surface-raised py-1 pl-7 pr-2 text-xs text-foreground placeholder:text-muted-foreground"
			/>
		</div>

		<div role="tablist" aria-label="Categorias do toolbelt" class="grid grid-cols-3 gap-1 text-xs">
			<button
				type="button"
				role="tab"
				aria-selected={activeTab === 'mcp'}
				onclick={() => (activeTab = 'mcp')}
				class="rounded px-2 py-1 font-medium {activeTab === 'mcp'
					? 'bg-selected text-foreground'
					: 'text-muted-foreground hover:bg-hover hover:text-foreground'}"
			>
				MCP ({mcpEnabledCount}/{data?.servers.length ?? 0})
			</button>
			<button
				type="button"
				role="tab"
				aria-selected={activeTab === 'skills'}
				onclick={() => (activeTab = 'skills')}
				class="rounded px-2 py-1 font-medium {activeTab === 'skills'
					? 'bg-selected text-foreground'
					: 'text-muted-foreground hover:bg-hover hover:text-foreground'}"
			>
				Skills ({skillsEnabledCount}/{data?.skills.length ?? 0})
			</button>
			<button
				type="button"
				role="tab"
				aria-selected={activeTab === 'plugins'}
				onclick={() => (activeTab = 'plugins')}
				class="rounded px-2 py-1 font-medium {activeTab === 'plugins'
					? 'bg-selected text-foreground'
					: 'text-muted-foreground hover:bg-hover hover:text-foreground'}"
			>
				Plugins ({pluginsEnabledCount}/{data?.plugins.length ?? 0})
			</button>
		</div>
	</div>

	<div class="flex-1 overflow-auto p-3 space-y-2 min-h-0">
		{#if !effectiveProfile}
			<p class="text-xs text-muted-foreground">
				Crie ou selecione um perfil para gerenciar ferramentas.
			</p>
		{:else if error}
			<div
				class="rounded-md border border-status-blocked bg-status-blocked-soft p-2 text-xs text-foreground"
			>
				{error}
			</div>
		{:else if loading && !data}
			<p class="text-xs text-muted-foreground">Carregando toolbelt…</p>
		{:else if data}
			{#if problemChecks.length > 0}
				<details class="rounded-md border border-border bg-canvas p-2 text-xs">
					<summary class="cursor-pointer font-medium text-amber-500 flex items-center gap-1">
						<AlertTriangle class="size-3 shrink-0" aria-hidden="true" />
						<span>{data.errors} erro(s) · {data.warnings} aviso(s)</span>
					</summary>
					<ul class="mt-2 space-y-1 text-[11px] font-mono text-muted-foreground">
						{#each problemChecks as check (`${check.name}:${check.message}`)}
							<li class="flex items-start gap-1">
								{#if check.status === 'error'}
									<XCircle class="size-3 shrink-0 text-status-blocked mt-0.5" aria-hidden="true" />
								{:else}
									<AlertTriangle class="size-3 shrink-0 text-amber-500 mt-0.5" aria-hidden="true" />
								{/if}
								<span class="break-words">{check.message}</span>
							</li>
						{/each}
					</ul>
				</details>
			{/if}

			{#if activeTab === 'mcp'}
				{#if mcpIsolated}
					<p class="rounded border border-border bg-canvas p-2 text-[11px] text-muted-foreground">
						MCP está isolado nesta conta. Alterne para compartilhado para ativar ou desativar
						servidores individuais.
					</p>
				{/if}
				{#if filteredServers.length === 0}
					<p class="text-xs text-muted-foreground">Nenhum servidor MCP encontrado.</p>
				{:else}
					{#each filteredServers as srv (`${srv.source}:${srv.id ?? srv.name}`)}
						<article
							class="rounded-md border border-border bg-canvas p-2 text-xs flex items-start justify-between gap-2 {!srv.disabled
								? ''
								: 'opacity-65'}"
						>
							<div class="min-w-0 space-y-0.5">
								<div class="flex items-center gap-1.5 font-medium text-foreground">
									{#if srv.status === 'error'}
										<XCircle class="size-3 shrink-0 text-status-blocked" aria-hidden="true" />
									{:else if srv.status === 'warning'}
										<AlertTriangle class="size-3 shrink-0 text-amber-500" aria-hidden="true" />
									{:else}
										<CheckCircle2 class="size-3 shrink-0 text-status-done" aria-hidden="true" />
									{/if}
									<span class="truncate">{srv.name}</span>
								</div>
								<div class="text-[11px] font-mono text-muted-foreground truncate">
									{srv.transport}: {srv.transport === 'http' ? srv.url : srv.command}
								</div>
							</div>
							<button
								type="button"
								role="switch"
								aria-checked={!srv.disabled}
								aria-label={`${!srv.disabled ? 'Desativar' : 'Ativar'} MCP ${srv.name}`}
								disabled={mcpIsolated || busyKey === `mcp:${srv.id ?? srv.name}`}
								onclick={() => void toggleItem('mcp', srv.id ?? srv.name, Boolean(srv.disabled))}
								class="shrink-0 rounded-full border px-2 py-0.5 text-[11px] font-medium disabled:opacity-40 tactile-press {!srv.disabled
									? 'border-status-done bg-status-done-soft text-status-done'
									: 'border-border bg-surface-raised text-muted-foreground'}"
							>
								{!srv.disabled ? 'Ativo' : 'Off'}
							</button>
						</article>
					{/each}
				{/if}
			{:else if activeTab === 'skills'}
				{#if skillsIsolated}
					<p class="rounded border border-border bg-canvas p-2 text-[11px] text-muted-foreground">
						Skills e plugins estão isolados nesta conta. Alterne para compartilhado para ativar ou
						desativar itens individuais.
					</p>
				{/if}
				{#if filteredSkills.length === 0}
					<p class="text-xs text-muted-foreground">Nenhuma skill encontrada.</p>
				{:else}
					{#each filteredSkills as skill (`${skill.source}:${skill.id ?? skill.name}`)}
						<article
							class="rounded-md border border-border bg-canvas p-2 text-xs flex items-start justify-between gap-2 {!skill.disabled
								? ''
								: 'opacity-65'}"
						>
							<div class="min-w-0 space-y-0.5">
								<div class="flex items-center gap-1.5 font-medium text-foreground">
									{#if skill.status === 'error'}
										<XCircle class="size-3 shrink-0 text-status-blocked" aria-hidden="true" />
									{:else if skill.status === 'warning'}
										<AlertTriangle class="size-3 shrink-0 text-amber-500" aria-hidden="true" />
									{:else}
										<CheckCircle2 class="size-3 shrink-0 text-status-done" aria-hidden="true" />
									{/if}
									<span class="truncate">{skill.name}</span>
								</div>
								{#if skill.id && skill.id !== skill.name}
									<div class="text-[10px] font-mono text-muted-foreground truncate">
										{skill.id}
									</div>
								{/if}
								{#if skill.description}
									<p class="text-[11px] text-muted-foreground line-clamp-2">{skill.description}</p>
								{/if}
							</div>
							<button
								type="button"
								role="switch"
								aria-checked={!skill.disabled}
								aria-label={`${!skill.disabled ? 'Desativar' : 'Ativar'} skill ${skill.name}`}
								disabled={skillsIsolated || busyKey === `skills:${skill.id ?? skill.name}`}
								onclick={() =>
									void toggleItem('skills', skill.id ?? skill.name, Boolean(skill.disabled))}
								class="shrink-0 rounded-full border px-2 py-0.5 text-[11px] font-medium disabled:opacity-40 tactile-press {!skill.disabled
									? 'border-status-done bg-status-done-soft text-status-done'
									: 'border-border bg-surface-raised text-muted-foreground'}"
							>
								{!skill.disabled ? 'Ativo' : 'Off'}
							</button>
						</article>
					{/each}
				{/if}
			{:else}
				{#if skillsIsolated}
					<p class="rounded border border-border bg-canvas p-2 text-[11px] text-muted-foreground">
						Skills e plugins estão isolados nesta conta. Alterne para compartilhado para ativar ou
						desativar itens individuais.
					</p>
				{/if}
				{#if filteredPlugins.length === 0}
					<p class="text-xs text-muted-foreground">Nenhum plugin encontrado.</p>
				{:else}
					{#each filteredPlugins as plugin (`${plugin.source}:${plugin.id ?? plugin.name}`)}
						<article
							class="rounded-md border border-border bg-canvas p-2 text-xs flex items-start justify-between gap-2 {!plugin.disabled
								? ''
								: 'opacity-65'}"
						>
							<div class="min-w-0 space-y-0.5">
								<div class="flex items-center gap-1.5 font-medium text-foreground">
									{#if plugin.status === 'error'}
										<XCircle class="size-3 shrink-0 text-status-blocked" aria-hidden="true" />
									{:else if plugin.status === 'warning'}
										<AlertTriangle class="size-3 shrink-0 text-amber-500" aria-hidden="true" />
									{:else}
										<CheckCircle2 class="size-3 shrink-0 text-status-done" aria-hidden="true" />
									{/if}
									<span class="truncate">{plugin.name}</span>
								</div>
								{#if plugin.id && plugin.id !== plugin.name}
									<div class="text-[10px] font-mono text-muted-foreground truncate">
										{plugin.id}
									</div>
								{/if}
							</div>
							<button
								type="button"
								role="switch"
								aria-checked={!plugin.disabled}
								aria-label={`${!plugin.disabled ? 'Desativar' : 'Ativar'} plugin ${plugin.name}`}
								disabled={skillsIsolated || busyKey === `plugins:${plugin.id ?? plugin.name}`}
								onclick={() =>
									void toggleItem('plugins', plugin.id ?? plugin.name, Boolean(plugin.disabled))}
								class="shrink-0 rounded-full border px-2 py-0.5 text-[11px] font-medium disabled:opacity-40 tactile-press {!plugin.disabled
									? 'border-status-done bg-status-done-soft text-status-done'
									: 'border-border bg-surface-raised text-muted-foreground'}"
							>
								{!plugin.disabled ? 'Ativo' : 'Off'}
							</button>
						</article>
					{/each}
				{/if}
			{/if}
		{/if}
	</div>
</aside>
