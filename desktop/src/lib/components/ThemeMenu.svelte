<script lang="ts">
	import { Popover } from 'bits-ui';
	import Moon from '@lucide/svelte/icons/moon';
	import Palette from '@lucide/svelte/icons/palette';
	import Sun from '@lucide/svelte/icons/sun';
	import Monitor from '@lucide/svelte/icons/monitor';
	import type { UIThemeSnapshot } from '$lib/types';

	let scheme = $state<'dark' | 'light' | 'system'>('dark');
	let palette = $state('default');
	let accent = $state('neutral');

	const quickPalettes = [
		'default',
		'nord',
		'catppuccin',
		'tokyonight',
		'gruvbox',
		'paper',
		'contrast'
	];
	const quickAccents = ['neutral', 'blue', 'emerald', 'violet', 'amber', 'rose', 'teal'];

	$effect(() => {
		const api = window.UITheme;
		if (!api) return;
		const sync = (snap: Readonly<UIThemeSnapshot>) => {
			scheme = snap.theme;
			palette = snap.palette;
			accent = snap.accent;
		};
		sync(api.getState());
		return api.subscribe(sync);
	});

	function setScheme(next: 'dark' | 'light' | 'system') {
		window.UITheme?.apply(next, palette, { transition: true });
	}

	function setPalette(next: string) {
		window.UITheme?.apply(scheme, next, { transition: true });
	}

	function setAccent(next: string) {
		window.UITheme?.accent(next);
	}
</script>

<Popover.Root>
	<Popover.Trigger
		aria-label="Aparência e tema"
		class="window-titlebar-nodrag grid size-8 place-items-center rounded-md text-muted-foreground hover:bg-hover hover:text-foreground tactile-press"
	>
		<Palette class="size-4" aria-hidden="true" />
	</Popover.Trigger>
	<Popover.Portal>
		<Popover.Content sideOffset={6} align="end" class="mg-popover-content w-64 p-3 space-y-3">
			<div class="space-y-2">
				<div class="text-xs font-medium text-muted-foreground">Esquema</div>
				<div class="grid grid-cols-3 gap-1 rounded-md bg-muted p-1">
					<button
						type="button"
						onclick={() => setScheme('dark')}
						class="flex items-center justify-center gap-1 rounded px-2 py-1 text-xs font-medium {scheme ===
						'dark'
							? 'bg-surface-raised text-foreground shadow-sm'
							: 'text-muted-foreground hover:text-foreground'}"
					>
						<Moon class="size-3" aria-hidden="true" />
						Escuro
					</button>
					<button
						type="button"
						onclick={() => setScheme('light')}
						class="flex items-center justify-center gap-1 rounded px-2 py-1 text-xs font-medium {scheme ===
						'light'
							? 'bg-surface-raised text-foreground shadow-sm'
							: 'text-muted-foreground hover:text-foreground'}"
					>
						<Sun class="size-3" aria-hidden="true" />
						Claro
					</button>
					<button
						type="button"
						onclick={() => setScheme('system')}
						class="flex items-center justify-center gap-1 rounded px-2 py-1 text-xs font-medium {scheme ===
						'system'
							? 'bg-surface-raised text-foreground shadow-sm'
							: 'text-muted-foreground hover:text-foreground'}"
					>
						<Monitor class="size-3" aria-hidden="true" />
						Auto
					</button>
				</div>
			</div>

			<div class="space-y-2">
				<div class="text-xs font-medium text-muted-foreground">Paleta</div>
				<div class="flex flex-wrap gap-1">
					{#each quickPalettes as p (p)}
						<button
							type="button"
							onclick={() => setPalette(p)}
							class="rounded-md border px-2 py-1 text-xs capitalize {palette === p
								? 'border-primary bg-selected text-foreground'
								: 'border-border bg-card text-muted-foreground hover:text-foreground'}"
						>
							{p}
						</button>
					{/each}
				</div>
			</div>

			<div class="space-y-2">
				<div class="text-xs font-medium text-muted-foreground">Acento</div>
				<div class="flex flex-wrap gap-1">
					{#each quickAccents as a (a)}
						<button
							type="button"
							onclick={() => setAccent(a)}
							class="rounded-md border px-2 py-1 text-xs capitalize {accent === a
								? 'border-primary bg-selected text-foreground'
								: 'border-border bg-card text-muted-foreground hover:text-foreground'}"
						>
							{a}
						</button>
					{/each}
				</div>
			</div>
		</Popover.Content>
	</Popover.Portal>
</Popover.Root>
