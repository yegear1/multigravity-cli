<script lang="ts">
	import { page } from '$app/state';
	import DevLogsPanel from '$lib/components/DevLogsPanel.svelte';
	import RightInspector from '$lib/components/RightInspector.svelte';
	import SidecarPanel from '$lib/components/SidecarPanel.svelte';
	import Sidebar from '$lib/components/Sidebar.svelte';
	import StageViewport from '$lib/components/StageViewport.svelte';
	import StatusBar from '$lib/components/StatusBar.svelte';
	import SwarmView from '$lib/components/SwarmView.svelte';
	import TitleBar from '$lib/components/TitleBar.svelte';
	import ToolbeltPanel from '$lib/components/ToolbeltPanel.svelte';
	import FailoverDialog from '$lib/components/dialogs/FailoverDialog.svelte';
	import GoToPicker from '$lib/components/dialogs/GoToPicker.svelte';
	import NewProfileDialog from '$lib/components/dialogs/NewProfileDialog.svelte';
	import NewSessionDialog from '$lib/components/dialogs/NewSessionDialog.svelte';
	import WelcomeBackModal from '$lib/components/dialogs/WelcomeBackModal.svelte';
	import { getFleet } from '$lib/state/fleet.svelte';

	const fleet = getFleet();
	const popoutSessionId = $derived(page.url.searchParams.get('popout'));
	const popoutHubProfile = $derived(page.url.searchParams.get('popout_hub'));
	const isPopout = $derived(Boolean(popoutSessionId || popoutHubProfile));
	const popoutSession = $derived(
		popoutSessionId ? (fleet.sessions.find((s) => s.id === popoutSessionId) ?? null) : null
	);

	function handleKeydown(e: KeyboardEvent) {
		if (isPopout) return;
		const mod = e.ctrlKey || e.metaKey;
		if (mod && e.key.toLowerCase() === 'k') {
			e.preventDefault();
			fleet.goToOpen = !fleet.goToOpen;
			return;
		}
		if (mod && e.key === 'Tab') {
			e.preventDefault();
			if (fleet.stageKind === 'hub' && fleet.hubs.length > 0) {
				fleet.stepHub(e.shiftKey ? -1 : 1);
			} else {
				fleet.stepSession(e.shiftKey ? -1 : 1);
			}
			return;
		}
		if (mod && /^[1-9]$/.test(e.key)) {
			const idx = Number(e.key) - 1;
			if (fleet.stageKind === 'hub' && fleet.hubs.length > 0) {
				const hub = fleet.hubs[idx];
				if (hub) {
					e.preventDefault();
					fleet.selectHub(hub.profile, true);
				}
				return;
			}
			const target = fleet.sessions[idx];
			if (target) {
				e.preventDefault();
				fleet.selectSession(target.id, true);
			}
		}
	}
</script>

<svelte:window onkeydown={handleKeydown} />

<div class="deck-shell">
	<TitleBar
		popoutTitle={popoutHubProfile
			? `Antigravity — ${popoutHubProfile}`
			: popoutSessionId
				? `${popoutSession?.profile ?? 'Sessão'} — ${popoutSession?.label ?? popoutSessionId}`
				: undefined}
	/>

	<div class="flex flex-1 min-h-0 overflow-hidden">
		{#if !isPopout && fleet.sidebarOpen}
			<Sidebar />
		{/if}

		{#if !isPopout && fleet.swarmOpen}
			<SwarmView />
		{:else}
			<StageViewport {popoutSessionId} {popoutHubProfile} />
		{/if}

		{#if !isPopout && fleet.sidecarOpen}
			<SidecarPanel />
		{/if}

		{#if !isPopout && fleet.logsOpen}
			<DevLogsPanel />
		{/if}

		{#if !isPopout && fleet.toolbeltOpen}
			<ToolbeltPanel />
		{/if}

		{#if !isPopout && fleet.inspectorOpen}
			<RightInspector />
		{/if}
	</div>

	{#if !isPopout}
		<StatusBar />
	{/if}
</div>

<FailoverDialog />
<GoToPicker />
<NewProfileDialog />
<NewSessionDialog />
<WelcomeBackModal />
