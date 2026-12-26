<script lang="ts">
	import ArrowUpCircle from '@lucide/svelte/icons/arrow-up-circle';
	import RefreshCw from '@lucide/svelte/icons/refresh-cw';
	import Search from '@lucide/svelte/icons/search';
	import Send from '@lucide/svelte/icons/send';
	import { formatExecutionFailover, parseMessageSegments } from '$lib/state/swarm';
	import type { SwarmBoardMessage, SwarmChannel, SwarmPostMessageInput } from '$lib/types';

	type Props = {
		messages: SwarmBoardMessage[];
		channels: SwarmChannel[];
		channelFilter: string;
		searchQuery: string;
		highlightedSeq: number | null;
		hasEarlier: boolean;
		loadingMore: boolean;
		busy: boolean;
		onchannelfilter: (channel: string) => void;
		onsearch: (value: string) => void;
		onjumpseq: (seq: number) => void;
		onloadearlier: () => Promise<void>;
		onsend: (input: SwarmPostMessageInput) => Promise<boolean>;
	};

	let {
		messages,
		channels,
		channelFilter,
		searchQuery,
		highlightedSeq,
		hasEarlier,
		loadingMore,
		busy,
		onchannelfilter,
		onsearch,
		onjumpseq,
		onloadearlier,
		onsend
	}: Props = $props();

	let composerChannel = $state('main');
	let composerAgent = $state('coordinator');
	let composerText = $state('');
	const messageEls: Record<number, HTMLElement | undefined> = {};

	$effect(() => {
		if (highlightedSeq !== null) {
			const el = messageEls[highlightedSeq];
			el?.scrollIntoView?.({ behavior: 'smooth', block: 'center' });
		}
	});

	function formatTime(iso: string): string {
		if (!iso) return '';
		const d = new Date(iso);
		if (Number.isNaN(d.getTime())) return iso;
		return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
	}

	async function handleSend(e: SubmitEvent) {
		e.preventDefault();
		const text = composerText.trim();
		if (!text) return;
		const ok = await onsend({
			agent: composerAgent.trim() || 'coordinator',
			channel: composerChannel || 'main',
			text
		});
		if (ok) composerText = '';
	}
</script>

<div class="flex flex-col gap-3 h-full min-h-0" data-testid="swarm-board-tab">
	<div class="flex flex-wrap items-center justify-between gap-2 shrink-0">
		<div class="flex flex-wrap items-center gap-1" role="group" aria-label="Channel filters">
			<button
				type="button"
				onclick={() => onchannelfilter('all')}
				aria-pressed={channelFilter === 'all'}
				class="rounded-full border px-2 py-1 text-xs font-medium {channelFilter === 'all'
					? 'border-primary bg-selected text-foreground'
					: 'border-border bg-card text-muted-foreground hover:bg-hover hover:text-foreground'}"
			>
				all
			</button>
			{#each channels as ch (ch.name)}
				<button
					type="button"
					onclick={() => onchannelfilter(ch.name)}
					aria-pressed={channelFilter === ch.name}
					class="rounded-full border px-2 py-1 text-xs font-mono {channelFilter === ch.name
						? 'border-primary bg-selected text-foreground'
						: 'border-border bg-card text-muted-foreground hover:bg-hover hover:text-foreground'}"
				>
					#{ch.name}{ch.archived ? ' (archived)' : ''}
				</button>
			{/each}
		</div>

		<div class="relative w-full sm:w-64">
			<Search
				class="pointer-events-none absolute left-2 top-1/2 size-3 -translate-y-1/2 text-muted-foreground"
				aria-hidden="true"
			/>
			<input
				type="search"
				aria-label="Search board messages"
				placeholder="Search messages, @agent, profile…"
				value={searchQuery}
				oninput={(e) => onsearch((e.currentTarget as HTMLInputElement).value)}
				class="w-full rounded border border-border bg-surface-raised py-1 pl-7 pr-2 text-xs text-foreground placeholder:text-muted-foreground"
			/>
		</div>
	</div>

	<div class="flex-1 overflow-y-auto space-y-2 min-h-0 pr-1">
		{#if hasEarlier}
			<div class="flex justify-center pb-1">
				<button
					type="button"
					disabled={loadingMore}
					onclick={() => void onloadearlier()}
					class="inline-flex items-center gap-1 rounded-full border border-border bg-card px-3 py-1 text-xs font-medium text-foreground hover:bg-hover disabled:opacity-50 tactile-press"
				>
					<ArrowUpCircle class="size-3" aria-hidden="true" />
					<span>{loadingMore ? 'Loading…' : 'Load earlier'}</span>
				</button>
			</div>
		{/if}

		{#if messages.length === 0}
			<div class="rounded-lg border border-dashed border-border bg-card p-6 text-center text-xs text-muted-foreground">
				No messages match the current filter.
			</div>
		{:else}
			{#each messages as msg (msg.seq)}
				<article
					bind:this={messageEls[msg.seq]}
					id={`swarm-msg-${msg.seq}`}
					data-testid={`swarm-msg-${msg.seq}`}
					data-highlighted={highlightedSeq === msg.seq ? 'true' : 'false'}
					class="rounded-lg border p-3 space-y-2 transition-colors {highlightedSeq === msg.seq
						? 'border-primary bg-selected'
						: 'border-border bg-card'}"
				>
					<header class="flex flex-wrap items-center justify-between gap-2 text-xs">
						<div class="flex flex-wrap items-center gap-2 min-w-0">
							<span class="font-mono font-semibold tabular-nums text-muted-foreground">
								#{msg.seq}
							</span>
							<span class="font-semibold text-foreground">{msg.agent}</span>
							<span class="rounded bg-canvas border border-border px-2 py-1 font-mono text-xs text-muted-foreground">
								#{msg.channel || 'main'}
							</span>
							{#if msg.mentions.length > 0 || msg.all}
								<span class="text-xs font-mono text-muted-foreground">
									→ {msg.all ? '@all' : msg.mentions.map((m) => `@${m}`).join(' ')}
								</span>
							{/if}
						</div>
						<div class="flex flex-wrap items-center gap-2">
							{#if msg.execution?.profile || msg.execution?.model}
								<span class="rounded-full border border-border bg-canvas px-2 py-1 text-xs font-mono text-foreground">
									{[msg.execution.profile, msg.execution.model].filter(Boolean).join(' · ')}
								</span>
							{/if}
							{#if formatExecutionFailover(msg.execution)}
								<span
									data-testid={`swarm-failover-badge-${msg.seq}`}
									class="inline-flex items-center gap-1 rounded-full bg-status-quota-soft px-2 py-1 text-xs font-mono font-medium text-status-quota"
								>
									<RefreshCw class="size-3" aria-hidden="true" />
									<span>{formatExecutionFailover(msg.execution)}</span>
								</span>
							{/if}
							<span class="text-xs font-mono tabular-nums text-muted-foreground">
								{formatTime(msg.time)}
							</span>
						</div>
					</header>

					<p class="text-xs text-foreground whitespace-pre-wrap break-words leading-relaxed">
						{#each parseMessageSegments(msg.text) as seg, idx (idx)}
							{#if seg.type === 'seq' && seg.seq}
								<button
									type="button"
									onclick={() => onjumpseq(seg.seq!)}
									class="inline rounded border border-primary bg-selected px-1 font-mono text-xs font-semibold text-foreground hover:opacity-80"
								>
									{seg.value}
								</button>
							{:else}
								{seg.value}
							{/if}
						{/each}
					</p>
				</article>
			{/each}
		{/if}
	</div>

	<form
		onsubmit={handleSend}
		data-testid="swarm-board-composer"
		class="shrink-0 rounded-lg border border-border bg-card p-3 space-y-2"
	>
		<div class="flex flex-wrap items-center gap-2 text-xs">
			<label for="swarm-composer-channel" class="sr-only">Channel</label>
			<select
				id="swarm-composer-channel"
				bind:value={composerChannel}
				class="text-xs text-foreground"
			>
				{#each channels.filter((c) => !c.archived) as ch (ch.name)}
					<option value={ch.name}>#{ch.name}</option>
				{/each}
			</select>
			<label for="swarm-composer-agent" class="sr-only">Agent sender</label>
			<input
				id="swarm-composer-agent"
				type="text"
				placeholder="coordinator"
				bind:value={composerAgent}
				class="w-36 rounded border border-border bg-surface-raised px-2 py-1 font-mono text-foreground placeholder:text-muted-foreground"
			/>
		</div>
		<div class="flex items-end gap-2">
			<label for="swarm-composer-text" class="sr-only">Message</label>
			<textarea
				id="swarm-composer-text"
				rows="2"
				placeholder="Post update, @mention a worker, or cite #seq…"
				bind:value={composerText}
				class="flex-1 rounded border border-border bg-surface-raised px-2 py-1 text-xs text-foreground placeholder:text-muted-foreground resize-none"
			></textarea>
			<button
				type="submit"
				disabled={busy || !composerText.trim()}
				class="inline-flex items-center gap-1 rounded bg-primary px-3 py-2 text-xs font-medium text-primary-foreground hover:opacity-90 disabled:opacity-50 tactile-press"
			>
				<Send class="size-3" aria-hidden="true" />
				<span>Send</span>
			</button>
		</div>
	</form>
</div>
