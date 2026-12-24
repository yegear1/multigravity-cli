<script lang="ts">
	import '../app.css';
	import type { Snippet } from 'svelte';
	import { Toaster } from 'svelte-sonner';
	import { setFleet } from '$lib/state/fleet.svelte';

	type Props = { children: Snippet };
	let { children }: Props = $props();

	const fleet = setFleet();

	$effect(() => {
		void fleet.init();
		const onVisibility = () => fleet.handleVisibilityChange(document.hidden);
		document.addEventListener('visibilitychange', onVisibility);
		return () => {
			document.removeEventListener('visibilitychange', onVisibility);
			fleet.destroy();
		};
	});
</script>

{@render children()}
<Toaster position="bottom-right" richColors closeButton closeButtonAriaLabel="Fechar notificação" />
