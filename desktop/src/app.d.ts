import type { UIThemeSnapshot } from '$lib/types';

declare global {
	interface UIThemeAPI {
		apply(
			theme?: 'dark' | 'light' | 'system',
			palette?: string,
			options?: { transition?: boolean }
		): void;
		accent(value?: string): void;
		font(value?: string): void;
		density(value?: 'comfortable' | 'compact'): void;
		motion(value?: 'full' | 'snappy' | 'off'): void;
		access(settings?: {
			textScale?: number;
			reduceTransparency?: boolean;
			underlineLinks?: boolean;
		}): void;
		getState(): Readonly<UIThemeSnapshot>;
		subscribe(fn: (snapshot: Readonly<UIThemeSnapshot>) => void): () => void;
		readonly palettes: readonly string[];
		readonly accents: readonly string[];
		readonly fonts: readonly string[];
		readonly densities: readonly string[];
		readonly motions: readonly string[];
	}

	interface Window {
		UITheme?: UIThemeAPI;
		__TAURI_INTERNALS__?: Record<string, unknown>;
	}
}

export {};
