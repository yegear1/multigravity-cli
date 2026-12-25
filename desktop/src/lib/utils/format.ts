export function formatPct(value: number | null | undefined): string {
	if (value === null || value === undefined || Number.isNaN(value)) return '—';
	return `${Math.round(Math.max(0, Math.min(100, value)))}%`;
}

export function formatRam(mb: number | null | undefined): string {
	if (mb === null || mb === undefined || Number.isNaN(mb) || mb <= 0) return '—';
	if (mb >= 1024) return `${(mb / 1024).toFixed(1)} GB`;
	return `${Math.round(mb)} MB`;
}

export function formatTokens(count: number | null | undefined): string {
	if (count === null || count === undefined || Number.isNaN(count) || count < 0) return '—';
	if (count >= 1_000_000) return `${(count / 1_000_000).toFixed(1)}M`;
	if (count >= 1_000) return `${(count / 1_000).toFixed(1)}k`;
	return `${Math.round(count)}`;
}

export function pathBasename(input: string | undefined): string {
	if (!input) return 'projeto';
	const cleaned = input.replace(/[\\/]+$/, '');
	const parts = cleaned.split(/[\\/]/);
	return parts[parts.length - 1] || input;
}

export function shortPath(input: string | undefined, max = 38): string {
	if (!input) return '—';
	if (input.length <= max) return input;
	return `…${input.slice(-(max - 1))}`;
}

export function formatResetTimer(iso: string | null | undefined): string {
	if (!iso) return '—';
	const ts = Date.parse(iso);
	if (Number.isNaN(ts)) return iso;
	const diffMs = ts - Date.now();
	if (diffMs <= 0) return 'agora';
	const mins = Math.round(diffMs / 60000);
	if (mins < 60) return `${mins}m`;
	const hrs = Math.floor(mins / 60);
	const rem = mins % 60;
	if (hrs < 24) return rem > 0 ? `${hrs}h ${rem}m` : `${hrs}h`;
	const days = Math.floor(hrs / 24);
	return `${days}d ${hrs % 24}h`;
}

export function clampUnit(pct: number | null | undefined): number {
	if (pct === null || pct === undefined || Number.isNaN(pct)) return 0;
	return Math.max(0, Math.min(1, pct / 100));
}
