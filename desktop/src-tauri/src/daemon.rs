use serde::Serialize;
use std::env;
use std::io::{Read, Write};
use std::net::{TcpListener, TcpStream};
#[cfg(windows)]
use std::os::windows::process::CommandExt;
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::Mutex;
use std::time::{Duration, Instant};
use uuid::Uuid;

#[cfg(windows)]
const CREATE_NO_WINDOW: u32 = 0x0800_0000;

#[derive(Debug, Clone, Serialize)]
pub struct DaemonConfig {
    pub base_url: String,
    pub token: String,
    pub managed: bool,
    pub binary_found: bool,
    pub error: Option<String>,
}

pub struct DaemonHandle {
    config: DaemonConfig,
    child: Mutex<Option<Child>>,
}

impl DaemonHandle {
    pub fn start() -> Self {
        if let Ok(external_url) = env::var("MULTIGRAVITY_API_URL") {
            let trimmed = external_url.trim().trim_end_matches('/').to_string();
            if !trimmed.is_empty() {
                let token = env::var("MULTIGRAVITY_API_TOKEN")
                    .unwrap_or_default()
                    .trim()
                    .to_string();
                return Self {
                    config: DaemonConfig {
                        base_url: trimmed,
                        token,
                        managed: false,
                        binary_found: true,
                        error: None,
                    },
                    child: Mutex::new(None),
                };
            }
        }

        let Some(bin_path) = find_multigravity_binary() else {
            return Self {
                config: DaemonConfig {
                    base_url: "http://127.0.0.1:8989".to_string(),
                    token: String::new(),
                    managed: false,
                    binary_found: false,
                    error: Some(
                        "multigravity binary not found. Set MULTIGRAVITY_BIN or MULTIGRAVITY_API_URL."
                            .to_string(),
                    ),
                },
                child: Mutex::new(None),
            };
        };

        let port = match pick_free_port() {
            Ok(p) => p,
            Err(err) => {
                return Self {
                    config: DaemonConfig {
                        base_url: "http://127.0.0.1:8989".to_string(),
                        token: String::new(),
                        managed: false,
                        binary_found: true,
                        error: Some(format!("Failed to bind free loopback port: {err}")),
                    },
                    child: Mutex::new(None),
                };
            }
        };

        let token = Uuid::new_v4().to_string();
        let base_url = format!("http://127.0.0.1:{port}");
        let mut command = Command::new(&bin_path);
        command
            .args([
                "serve",
                "--host",
                "127.0.0.1",
                "--port",
                &port.to_string(),
                "--auth-token",
                &token,
            ])
            .stdin(Stdio::null())
            .stdout(Stdio::null())
            .stderr(Stdio::piped());
        #[cfg(windows)]
        {
            command.creation_flags(CREATE_NO_WINDOW);
        }
        let spawn_result = command.spawn();

        match spawn_result {
            Ok(mut child) => {
                if let (Some(stderr), Some(log_dir)) =
                    (child.stderr.take(), crate::server_log::default_log_dir())
                {
                    crate::server_log::spawn_capped_pipe(stderr, log_dir);
                }
                let healthy = wait_for_health(port, &mut child, Duration::from_secs(5));
                let error = if healthy {
                    None
                } else {
                    Some(format!(
                        "Managed daemon did not report /health OK on 127.0.0.1:{port} within 5s."
                    ))
                };
                Self {
                    config: DaemonConfig {
                        base_url,
                        token,
                        managed: true,
                        binary_found: true,
                        error,
                    },
                    child: Mutex::new(Some(child)),
                }
            }
            Err(err) => Self {
                config: DaemonConfig {
                    base_url,
                    token: String::new(),
                    managed: false,
                    binary_found: true,
                    error: Some(format!(
                        "Failed to launch {} serve: {err}",
                        bin_path.display()
                    )),
                },
                child: Mutex::new(None),
            },
        }
    }

    pub fn config(&self) -> DaemonConfig {
        self.config.clone()
    }

    pub fn shutdown(&self) {
        if let Ok(mut guard) = self.child.lock() {
            if let Some(mut child) = guard.take() {
                let _ = child.kill();
                let _ = child.wait();
            }
        }
    }
}

impl Drop for DaemonHandle {
    fn drop(&mut self) {
        self.shutdown();
    }
}

fn pick_free_port() -> std::io::Result<u16> {
    let listener = TcpListener::bind("127.0.0.1:0")?;
    Ok(listener.local_addr()?.port())
}

fn find_multigravity_binary() -> Option<PathBuf> {
    if let Ok(explicit) = env::var("MULTIGRAVITY_BIN") {
        let p = PathBuf::from(explicit.trim());
        if p.is_file() {
            return Some(p);
        }
    }

    let bin_name = if cfg!(windows) {
        "multigravity.exe"
    } else {
        "multigravity"
    };

    // Prefer the sidecar bundled right next to the installed desktop executable
    // (Tauri strips the target triple suffix on install, and keeps it in dev builds).
    if let Ok(exe_path) = env::current_exe() {
        if let Some(parent) = exe_path.parent() {
            let sibling = parent.join(bin_name);
            if sibling.is_file() {
                return Some(sibling);
            }
            if let Ok(entries) = std::fs::read_dir(parent) {
                for entry in entries.flatten() {
                    let path = entry.path();
                    if !path.is_file() {
                        continue;
                    }
                    if let Some(name) = path.file_name().and_then(|n| n.to_str()) {
                        let matches_sidecar = if cfg!(windows) {
                            name.starts_with("multigravity-") && name.ends_with(".exe")
                        } else {
                            name.starts_with("multigravity-")
                        };
                        if matches_sidecar {
                            return Some(path);
                        }
                    }
                }
            }
        }
    }

    let candidates = [
        PathBuf::from("../../bin").join(bin_name),
        PathBuf::from("../bin").join(bin_name),
        PathBuf::from("./bin").join(bin_name),
    ];

    for candidate in candidates {
        if candidate.is_file() {
            return Some(candidate.canonicalize().unwrap_or(candidate));
        }
    }

    find_on_path(bin_name)
}

fn find_on_path(binary: &str) -> Option<PathBuf> {
    let path_var = env::var_os("PATH")?;
    for dir in env::split_paths(&path_var) {
        let candidate = Path::new(&dir).join(binary);
        if candidate.is_file() {
            return Some(candidate);
        }
    }
    None
}

fn wait_for_health(port: u16, child: &mut Child, timeout: Duration) -> bool {
    let deadline = Instant::now() + timeout;
    let addr = format!("127.0.0.1:{port}");
    while Instant::now() < deadline {
        if let Ok(Some(_)) = child.try_wait() {
            return false;
        }
        if probe_health(&addr) {
            return true;
        }
        std::thread::sleep(Duration::from_millis(120));
    }
    false
}

fn probe_health(addr: &str) -> bool {
    let Ok(sock_addr) = addr.parse() else {
        return false;
    };
    let Ok(mut stream) = TcpStream::connect_timeout(&sock_addr, Duration::from_millis(250)) else {
        return false;
    };
    let _ = stream.set_read_timeout(Some(Duration::from_millis(250)));
    let _ = stream.set_write_timeout(Some(Duration::from_millis(250)));
    let req = format!("GET /health HTTP/1.1\r\nHost: {addr}\r\nConnection: close\r\n\r\n");
    if stream.write_all(req.as_bytes()).is_err() {
        return false;
    }
    let mut buf = [0u8; 128];
    match stream.read(&mut buf) {
        Ok(n) if n > 0 => {
            let head = String::from_utf8_lossy(&buf[..n]);
            head.starts_with("HTTP/1.1 200") || head.starts_with("HTTP/1.0 200")
        }
        _ => false,
    }
}
