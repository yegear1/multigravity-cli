<script lang="ts">
	import { page } from '$app/state';
	import RightInspector from '$lib/components/RightInspector.svelte';
	import SidecarPanel from '$lib/components/SidecarPanel.svelte';
	import Sidebar from '$lib/components/Sidebar.svelte';
	import StageViewport from '$lib/components/StageViewport.svelte';
	import StatusBar from '$lib/components/StatusBar.svelte';
	import TitleBar from '$lib/components/TitleBar.svelte';
	import FailoverDialog from '$lib/components/dialogs/FailoverDialog.svelte';
	import GoToPicker from '$lib/components/dialogs/GoToPicker.svelte';
	import NewProfileDialog from '$lib/components/dialogs/NewProfileDialog.svelte';
	import NewSessionDialog from '$lib/components/dialogs/NewSessionDialog.svelte';
	import WelcomeBackModal from '$lib/components/dialogs/WelcomeBackModal.svelte';
	import { getFleet } from '$lib/state/fleet.svelte';

	const fleet = getFleet();
	const popoutSessionId = $derived(page.url.searchParams.get('popout'));
	const popoutSession = $derived(
		popoutSessionId ? (fleet.sessions.find((s) => s.id === popoutSessionId) ?? null) : null
	);

	function handleKeydown(e: KeyboardEvent) {
		if (popoutSessionId) return;
		const mod = e.ctrlKey || e.metaKey;
		if (mod && e.key.toLowerCase() === 'k') {
			e.preventDefault();
			fleet.goToOpen = !fleet.goToOpen;
			return;
		}
		if (mod && e.key === 'Tab') {
			e.preventDefault();
			fleet.stepSession(e.shiftKey ? -1 : 1);
			return;
		}
		if (mod && /^[1-9]$/.test(e.key)) {
			const idx = Number(e.key) - 1;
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
		popoutTitle={popoutSessionId
			? `${popoutSession?.profile ?? 'Sessão'} — ${popoutSession?.label ?? popoutSessionId}`
			: undefined}
	/>

	<div class="flex flex-1 min-h-0 overflow-hidden">
		{#if !popoutSessionId && fleet.sidebarOpen}
			<Sidebar />
		{/if}

		<StageViewport {popoutSessionId} />

		{#if !popoutSessionId && fleet.sidecarOpen}
			<SidecarPanel />
		{/if}

		{#if !popoutSessionId && fleet.inspectorOpen}
			<RightInspector />
		{/if}
	</div>

	{#if !popoutSessionId}
		<StatusBar />
	{/if}
</div>

<FailoverDialog />
<GoToPicker />
<NewProfileDialog />
<NewSessionDialog />
<WelcomeBackModal />
