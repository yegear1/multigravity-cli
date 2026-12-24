import type { DaemonConfig } from '$lib/types';

export function isTauriRuntime(): boolean {
	return typeof window !== 'undefined' && typeof window.__TAURI_INTERNALS__ === 'object';
}

async function tauriInvoke<T>(cmd: string, args?: Record<string, unknown>): Promise<T> {
	const { invoke } = await import('@tauri-apps/api/core');
	return invoke<T>(cmd, args);
}

export async function getDaemonConfig(): Promise<DaemonConfig> {
	if (isTauriRuntime()) {
		return tauriInvoke<DaemonConfig>('get_daemon_config');
	}
	return {
		base_url: import.meta.env.VITE_MULTIGRAVITY_API_URL || 'http://127.0.0.1:8989',
		token: import.meta.env.VITE_MULTIGRAVITY_API_TOKEN || '',
		managed: false,
		binary_found: true,
		error: null
	};
}

export async function pickFolder(): Promise<string | null> {
	if (!isTauriRuntime()) return null;
	try {
		return await tauriInvoke<string | null>('pick_folder');
	} catch {
		return null;
	}
}

export async function openExternalUrl(url: string): Promise<boolean> {
	if (isTauriRuntime()) {
		try {
			await tauriInvoke('open_external_url', { url });
			return true;
		} catch {
			return false;
		}
	}
	if (typeof window !== 'undefined') {
		window.open(url, '_blank', 'noopener,noreferrer');
		return true;
	}
	return false;
}

export async function sendAttentionNotification(title: string, body: string): Promise<void> {
	if (isTauriRuntime()) {
		try {
			await tauriInvoke('send_attention_notification', { title, body });
		} catch {
			// Ignore notification permission errors in headless sessions
		}
		return;
	}
	if (typeof Notification !== 'undefined' && Notification.permission === 'granted') {
		new Notification(title, { body });
	}
}

export async function openPopoutWindow(sessionId: string, title: string): Promise<boolean> {
	if (isTauriRuntime()) {
		try {
			await tauriInvoke('open_popout_window', { sessionId, title });
			return true;
		} catch {
			return false;
		}
	}
	if (typeof window !== 'undefined') {
		const url = `${window.location.origin}${window.location.pathname}?popout=${encodeURIComponent(sessionId)}`;
		window.open(url, `mg-popout-${sessionId}`, 'width=980,height=680');
		return true;
	}
	return false;
}

export async function openPopoutHubWindow(profile: string, title: string): Promise<boolean> {
	if (isTauriRuntime()) {
		try {
			await tauriInvoke('open_popout_hub_window', { profile, title });
			return true;
		} catch {
			return false;
		}
	}
	if (typeof window !== 'undefined') {
		const url = `${window.location.origin}${window.location.pathname}?popout_hub=${encodeURIComponent(profile)}`;
		window.open(url, `mg-popout-hub-${profile}`, 'width=1200,height=800');
		return true;
	}
	return false;
}

export async function windowMinimize(): Promise<void> {
	if (!isTauriRuntime()) return;
	const { getCurrentWindow } = await import('@tauri-apps/api/window');
	await getCurrentWindow().minimize();
}

export async function windowToggleMaximize(): Promise<boolean> {
	if (!isTauriRuntime()) return false;
	const { getCurrentWindow } = await import('@tauri-apps/api/window');
	const win = getCurrentWindow();
	await win.toggleMaximize();
	return win.isMaximized();
}

export async function windowClose(): Promise<void> {
	if (!isTauriRuntime()) return;
	const { getCurrentWindow } = await import('@tauri-apps/api/window');
	await getCurrentWindow().close();
}

export async function windowStartDragging(): Promise<void> {
	if (!isTauriRuntime()) return;
	const { getCurrentWindow } = await import('@tauri-apps/api/window');
	await getCurrentWindow().startDragging();
}
