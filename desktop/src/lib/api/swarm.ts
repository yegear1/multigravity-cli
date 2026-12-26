import { ApiError, type ApiClient } from '$lib/api/client';
import type {
	SwarmAddMemberInput,
	SwarmAddMemberResponse,
	SwarmApplyInput,
	SwarmApplyResult,
	SwarmArchiveChannelResponse,
	SwarmCreateChannelInput,
	SwarmCreateChannelResponse,
	SwarmCreateInput,
	SwarmCreateResponse,
	SwarmDeleteResponse,
	SwarmDetailResponse,
	SwarmKillMemberResponse,
	SwarmMessagesResponse,
	SwarmMetrics,
	SwarmPostMessageInput,
	SwarmPostMessageResponse,
	SwarmStatus,
	SwarmSummary,
	SwarmUpdateInput,
	SwarmUpdateMemberInput,
	SwarmUpdateMemberResponse,
	SwarmUpdateResponse
} from '$lib/types';

interface Envelope<T> {
	success?: boolean;
	data?: T;
	error?: string;
}

function unwrap<T>(payload: unknown): T {
	if (payload && typeof payload === 'object' && 'success' in payload) {
		const env = payload as Envelope<T>;
		if (env.success === false) {
			throw new ApiError(env.error || 'Request failed', 400);
		}
		return env.data as T;
	}
	return payload as T;
}

function buildHeaders(token: string, hasBody: boolean): Record<string, string> {
	const headers: Record<string, string> = { Accept: 'application/json' };
	if (hasBody) headers['Content-Type'] = 'application/json';
	if (token) headers.Authorization = `Bearer ${token}`;
	return headers;
}

async function swarmRequest<T>(api: ApiClient, path: string, init?: RequestInit): Promise<T> {
	const baseUrl = api.baseUrl.replace(/\/+$/, '');
	const hasBody = init?.body !== undefined;
	const res = await fetch(`${baseUrl}${path}`, {
		...init,
		headers: buildHeaders(api.token, hasBody)
	});
	const text = await res.text();
	let parsed: unknown = null;
	if (text) {
		try {
			parsed = JSON.parse(text);
		} catch {
			parsed = text;
		}
	}
	if (!res.ok) {
		const msg =
			parsed && typeof parsed === 'object' && 'error' in parsed
				? String((parsed as { error: unknown }).error)
				: res.statusText || `HTTP ${res.status}`;
		const traceId = res.headers.get('X-Request-ID') ?? undefined;
		throw new ApiError(msg, res.status, traceId);
	}
	return unwrap<T>(parsed);
}

function withQuery(path: string, params: Record<string, string | number | boolean | undefined>): string {
	const qs = new URLSearchParams();
	for (const [key, value] of Object.entries(params)) {
		if (value === undefined || value === '') continue;
		qs.set(key, String(value));
	}
	const encoded = qs.toString();
	return encoded ? `${path}?${encoded}` : path;
}

export async function listSwarms(
	api: ApiClient,
	repoPath: string,
	status?: SwarmStatus
): Promise<SwarmSummary[]> {
	const path = withQuery('/api/v1/swarms', { repo: repoPath, status });
	const data = await swarmRequest<SwarmSummary[] | null>(api, path);
	return Array.isArray(data) ? data : [];
}

export async function createSwarm(
	api: ApiClient,
	input: SwarmCreateInput
): Promise<SwarmCreateResponse> {
	return swarmRequest<SwarmCreateResponse>(api, '/api/v1/swarms', {
		method: 'POST',
		body: JSON.stringify(input)
	});
}

export interface GetSwarmOptions {
	repoPath: string;
	since?: number;
	tail?: number;
	channel?: string;
	viewer?: string;
	etag?: string;
}

export async function getSwarm(
	api: ApiClient,
	id: string,
	opts: GetSwarmOptions
): Promise<SwarmDetailResponse> {
	const path = withQuery(`/api/v1/swarms/${encodeURIComponent(id)}`, {
		repo: opts.repoPath,
		since: opts.since && opts.since > 0 ? opts.since : undefined,
		tail: opts.tail && opts.tail > 0 ? opts.tail : undefined,
		channel: opts.channel && opts.channel !== 'all' ? opts.channel : undefined,
		viewer: opts.viewer,
		etag: opts.etag
	});
	return swarmRequest<SwarmDetailResponse>(api, path);
}

export async function updateSwarm(
	api: ApiClient,
	id: string,
	repoPath: string,
	input: SwarmUpdateInput
): Promise<SwarmUpdateResponse> {
	const path = withQuery(`/api/v1/swarms/${encodeURIComponent(id)}`, { repo: repoPath });
	return swarmRequest<SwarmUpdateResponse>(api, path, {
		method: 'PATCH',
		body: JSON.stringify(input)
	});
}

export async function deleteSwarm(
	api: ApiClient,
	id: string,
	repoPath: string,
	opts: { force?: boolean; pruneWorktrees?: boolean } = {}
): Promise<SwarmDeleteResponse> {
	const path = withQuery(`/api/v1/swarms/${encodeURIComponent(id)}`, {
		repo: repoPath,
		force: opts.force ? 'true' : undefined,
		prune_worktrees: opts.pruneWorktrees ? 'true' : undefined
	});
	return swarmRequest<SwarmDeleteResponse>(api, path, { method: 'DELETE' });
}

export async function addSwarmMember(
	api: ApiClient,
	id: string,
	repoPath: string,
	input: SwarmAddMemberInput
): Promise<SwarmAddMemberResponse> {
	const path = withQuery(`/api/v1/swarms/${encodeURIComponent(id)}/members`, { repo: repoPath });
	return swarmRequest<SwarmAddMemberResponse>(api, path, {
		method: 'POST',
		body: JSON.stringify(input)
	});
}

export async function updateSwarmMember(
	api: ApiClient,
	id: string,
	name: string,
	repoPath: string,
	input: SwarmUpdateMemberInput
): Promise<SwarmUpdateMemberResponse> {
	const path = withQuery(
		`/api/v1/swarms/${encodeURIComponent(id)}/members/${encodeURIComponent(name)}`,
		{ repo: repoPath }
	);
	return swarmRequest<SwarmUpdateMemberResponse>(api, path, {
		method: 'PATCH',
		body: JSON.stringify(input)
	});
}

export async function killSwarmMember(
	api: ApiClient,
	id: string,
	name: string,
	repoPath: string,
	opts: { pruneWorktree?: boolean } = {}
): Promise<SwarmKillMemberResponse> {
	const path = withQuery(
		`/api/v1/swarms/${encodeURIComponent(id)}/members/${encodeURIComponent(name)}`,
		{
			repo: repoPath,
			prune_worktree: opts.pruneWorktree ? 'true' : undefined
		}
	);
	return swarmRequest<SwarmKillMemberResponse>(api, path, { method: 'DELETE' });
}

export async function postSwarmMessage(
	api: ApiClient,
	id: string,
	repoPath: string,
	input: SwarmPostMessageInput
): Promise<SwarmPostMessageResponse> {
	const path = withQuery(`/api/v1/swarms/${encodeURIComponent(id)}/messages`, { repo: repoPath });
	return swarmRequest<SwarmPostMessageResponse>(api, path, {
		method: 'POST',
		body: JSON.stringify(input)
	});
}

export interface GetSwarmMessagesOptions {
	repoPath: string;
	since?: number;
	before?: number;
	limit?: number;
	channel?: string;
	viewer?: string;
}

export async function getSwarmMessages(
	api: ApiClient,
	id: string,
	opts: GetSwarmMessagesOptions
): Promise<SwarmMessagesResponse> {
	const path = withQuery(`/api/v1/swarms/${encodeURIComponent(id)}/messages`, {
		repo: opts.repoPath,
		since: opts.since && opts.since > 0 ? opts.since : undefined,
		before: opts.before && opts.before > 0 ? opts.before : undefined,
		limit: opts.limit && opts.limit > 0 ? opts.limit : undefined,
		channel: opts.channel && opts.channel !== 'all' ? opts.channel : undefined,
		viewer: opts.viewer
	});
	const data = await swarmRequest<SwarmMessagesResponse>(api, path);
	return {
		head: typeof data?.head === 'number' ? data.head : 0,
		messages: Array.isArray(data?.messages) ? data.messages : []
	};
}

export async function createSwarmChannel(
	api: ApiClient,
	id: string,
	repoPath: string,
	input: SwarmCreateChannelInput
): Promise<SwarmCreateChannelResponse> {
	const path = withQuery(`/api/v1/swarms/${encodeURIComponent(id)}/channels`, { repo: repoPath });
	return swarmRequest<SwarmCreateChannelResponse>(api, path, {
		method: 'POST',
		body: JSON.stringify(input)
	});
}

export async function archiveSwarmChannel(
	api: ApiClient,
	id: string,
	channel: string,
	repoPath: string,
	actor?: string
): Promise<SwarmArchiveChannelResponse> {
	const path = withQuery(
		`/api/v1/swarms/${encodeURIComponent(id)}/channels/${encodeURIComponent(channel)}/archive`,
		{ repo: repoPath }
	);
	return swarmRequest<SwarmArchiveChannelResponse>(api, path, {
		method: 'POST',
		body: actor ? JSON.stringify({ actor }) : undefined
	});
}

export async function applySwarmMember(
	api: ApiClient,
	id: string,
	name: string,
	repoPath: string,
	input: SwarmApplyInput = {}
): Promise<SwarmApplyResult> {
	const path = withQuery(
		`/api/v1/swarms/${encodeURIComponent(id)}/members/${encodeURIComponent(name)}/apply`,
		{ repo: repoPath }
	);
	return swarmRequest<SwarmApplyResult>(api, path, {
		method: 'POST',
		body: JSON.stringify(input)
	});
}

export async function getSwarmMetrics(
	api: ApiClient,
	id: string,
	repoPath: string
): Promise<SwarmMetrics> {
	const path = withQuery(`/api/v1/swarms/${encodeURIComponent(id)}/metrics`, {
		repo: repoPath
	});
	return swarmRequest<SwarmMetrics>(api, path);
}

export function swarmFrameUrl(
	api: ApiClient,
	id: string,
	repoPath: string,
	framePath: string
): string {
	const baseUrl = api.baseUrl.replace(/\/+$/, '');
	const path = withQuery(`/api/v1/swarms/${encodeURIComponent(id)}/frame`, {
		repo: repoPath,
		path: framePath,
		token: api.token || undefined
	});
	return `${baseUrl}${path}`;
}
