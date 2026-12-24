//! Bounded daemon stderr log (`logs/servidor.log`), rotating the previous run.

use std::env;
use std::fs::{self, File};
use std::io::{self, Read, Write};
use std::path::{Path, PathBuf};
use std::thread;

const MAX_BYTES: u64 = 20 * 1024 * 1024;

/// Stops writing once the byte budget is exhausted instead of filling the disk.
pub struct CappedFile {
    file: File,
    left: u64,
}

impl CappedFile {
    pub fn open(folder: &Path) -> io::Result<Self> {
        let logs = folder.join("logs");
        fs::create_dir_all(&logs)?;
        let path = logs.join("servidor.log");
        if path.exists() {
            let _ = fs::rename(&path, logs.join("servidor-anterior.log"));
        }
        Ok(Self {
            file: File::create(path)?,
            left: MAX_BYTES,
        })
    }
}

impl Write for CappedFile {
    fn write(&mut self, data: &[u8]) -> io::Result<usize> {
        if let Some(left) = self.left.checked_sub(data.len() as u64) {
            self.file.write_all(data)?;
            self.left = left;
        }
        Ok(data.len())
    }

    fn flush(&mut self) -> io::Result<()> {
        self.file.flush()
    }
}

/// Default log root directory (`<HOME>/.multigravity`).
pub fn default_log_dir() -> Option<PathBuf> {
    if let Some(explicit) = env::var_os("MULTIGRAVITY_HOME") {
        if !explicit.is_empty() {
            return Some(PathBuf::from(explicit).join(".multigravity"));
        }
    }
    env::var_os("HOME")
        .or_else(|| env::var_os("USERPROFILE"))
        .map(|home| PathBuf::from(home).join(".multigravity"))
}

/// Copies a child process stream into a capped rotating log file on a background thread.
pub fn spawn_capped_pipe<R: Read + Send + 'static>(mut reader: R, folder: PathBuf) {
    let Ok(mut file) = CappedFile::open(&folder) else {
        return;
    };
    let _ = thread::Builder::new()
        .name("daemon-stderr-log".to_string())
        .spawn(move || {
            let mut buf = [0u8; 4096];
            loop {
                match reader.read(&mut buf) {
                    Ok(0) | Err(_) => break,
                    Ok(n) => {
                        let _ = file.write_all(&buf[..n]);
                        let _ = file.flush();
                    }
                }
            }
        });
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn stops_at_the_limit() {
        let dir = env::temp_dir().join(format!("mg-server-log-{}", std::process::id()));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        let path = dir.join("test.log");
        let mut log = CappedFile {
            file: File::create(&path).unwrap(),
            left: 5,
        };
        assert_eq!(log.write(b"abc").unwrap(), 3);
        assert_eq!(log.write(b"def").unwrap(), 3);
        assert_eq!(fs::read(&path).unwrap(), b"abc");
        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn rotates_previous_log() {
        let dir = env::temp_dir().join(format!("mg-server-rot-{}", std::process::id()));
        let _ = fs::remove_dir_all(&dir);
        let mut first = CappedFile::open(&dir).unwrap();
        first.write_all(b"old-run").unwrap();
        drop(first);

        let mut second = CappedFile::open(&dir).unwrap();
        second.write_all(b"new-run").unwrap();
        drop(second);

        assert_eq!(
            fs::read(dir.join("logs/servidor-anterior.log")).unwrap(),
            b"old-run"
        );
        assert_eq!(
            fs::read(dir.join("logs/servidor.log")).unwrap(),
            b"new-run"
        );
        let _ = fs::remove_dir_all(&dir);
    }
}
