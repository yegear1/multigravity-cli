import type { ITheme } from '@xterm/xterm';

function resolveTokenColor(varName: string): string | undefined {
	const raw = getComputedStyle(document.documentElement).getPropertyValue(varName).trim();
	if (!raw) return undefined;
	const canvas = document.createElement('canvas');
	canvas.width = 1;
	canvas.height = 1;
	const ctx = canvas.getContext('2d');
	if (!ctx) return undefined;
	ctx.clearRect(0, 0, 1, 1);
	ctx.fillStyle = raw;
	ctx.fillRect(0, 0, 1, 1);
	const [r, g, b, a] = ctx.getImageData(0, 0, 1, 1).data;
	if (a === 0) return undefined;
	const toHex = (n: number) => n.toString(16).padStart(2, '0');
	return `#${toHex(r)}${toHex(g)}${toHex(b)}`;
}

export function readTerminalTheme(): ITheme {
	return {
		background: resolveTokenColor('--canvas'),
		foreground: resolveTokenColor('--ink'),
		cursor: resolveTokenColor('--accent'),
		selectionBackground: resolveTokenColor('--selection-bg'),
		selectionForeground: resolveTokenColor('--selection-ink')
	};
}

export function readMonoFont(): string {
	const raw = getComputedStyle(document.documentElement).getPropertyValue('--font-mono').trim();
	return raw || 'ui-monospace, SFMono-Regular, Menlo, monospace';
}
