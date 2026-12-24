mod daemon;
mod server_log;

use daemon::{DaemonConfig, DaemonHandle};
use tauri::{AppHandle, Manager, RunEvent, State, WebviewUrl, WebviewWindowBuilder};
use tauri_plugin_dialog::DialogExt;
use tauri_plugin_notification::NotificationExt;
use tauri_plugin_opener::OpenerExt;

#[tauri::command]
fn get_daemon_config(state: State<'_, DaemonHandle>) -> DaemonConfig {
    state.config()
}

#[tauri::command]
async fn pick_folder(app: AppHandle) -> Option<String> {
    let (tx, rx) = std::sync::mpsc::channel();
    app.dialog().file().pick_folder(move |folder| {
        let value = folder.map(|path| path.to_string());
        let _ = tx.send(value);
    });
    rx.recv().ok().flatten()
}

#[tauri::command]
fn open_external_url(app: AppHandle, url: String) -> Result<(), String> {
    let parsed = url.trim();
    if !(parsed.starts_with("http://") || parsed.starts_with("https://")) {
        return Err("Only http:// and https:// URLs are allowed.".to_string());
    }
    app.opener()
        .open_url(parsed, None::<&str>)
        .map_err(|err| err.to_string())
}

#[tauri::command]
fn send_attention_notification(app: AppHandle, title: String, body: String) -> Result<(), String> {
    app.notification()
        .builder()
        .title(title)
        .body(body)
        .show()
        .map_err(|err| err.to_string())
}

#[tauri::command]
fn open_popout_window(app: AppHandle, session_id: String, title: String) -> Result<(), String> {
    let sanitized: String = session_id
        .chars()
        .map(|ch| if ch.is_ascii_alphanumeric() { ch } else { '-' })
        .collect();
    let label = format!("popout-{sanitized}");

    if let Some(existing) = app.get_webview_window(&label) {
        let _ = existing.set_focus();
        return Ok(());
    }

    let url = format!("index.html?popout={}", urlencoding_simple(&session_id));
    WebviewWindowBuilder::new(&app, label, WebviewUrl::App(url.into()))
        .title(if title.trim().is_empty() {
            "MultiGravity Session".to_string()
        } else {
            title
        })
        .inner_size(980.0, 680.0)
        .min_inner_size(520.0, 360.0)
        .decorations(false)
        .resizable(true)
        .build()
        .map_err(|err| err.to_string())?;

    Ok(())
}

#[tauri::command]
fn open_popout_hub_window(app: AppHandle, profile: String, title: String) -> Result<(), String> {
    let sanitized: String = profile
        .chars()
        .map(|ch| if ch.is_ascii_alphanumeric() { ch } else { '-' })
        .collect();
    let label = format!("popout-hub-{sanitized}");

    if let Some(existing) = app.get_webview_window(&label) {
        let _ = existing.set_focus();
        return Ok(());
    }

    let url = format!("index.html?popout_hub={}", urlencoding_simple(&profile));
    WebviewWindowBuilder::new(&app, label, WebviewUrl::App(url.into()))
        .title(if title.trim().is_empty() {
            format!("Antigravity — {profile}")
        } else {
            title
        })
        .inner_size(1200.0, 800.0)
        .min_inner_size(640.0, 480.0)
        .decorations(false)
        .resizable(true)
        .build()
        .map_err(|err| err.to_string())?;

    Ok(())
}

fn urlencoding_simple(input: &str) -> String {
    let mut out = String::with_capacity(input.len());
    for byte in input.bytes() {
        if byte.is_ascii_alphanumeric() || matches!(byte, b'-' | b'_' | b'.' | b'~') {
            out.push(byte as char);
        } else {
            out.push_str(&format!("%{byte:02X}"));
        }
    }
    out
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    let daemon_handle = DaemonHandle::start();
    let app = tauri::Builder::default()
        .manage(daemon_handle)
        .plugin(tauri_plugin_shell::init())
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_notification::init())
        .plugin(tauri_plugin_opener::init())
        .invoke_handler(tauri::generate_handler![
            get_daemon_config,
            pick_folder,
            open_external_url,
            send_attention_notification,
            open_popout_window,
            open_popout_hub_window
        ])
        .build(tauri::generate_context!())
        .expect("error while building MultiGravity Desktop application");

    app.run(|app_handle, event| {
        if let RunEvent::Exit = event {
            if let Some(state) = app_handle.try_state::<DaemonHandle>() {
                state.shutdown();
            }
        }
    });
}
