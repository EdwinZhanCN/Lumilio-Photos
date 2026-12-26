//! What the desktop app does natively: runs the `lumilio-server` packaged
//! beside its own executable.
use nsh_core::prelude::*;
use server_process::{Config, Server};
use std::{
    path::{Path, PathBuf},
    sync::{
        Mutex, MutexGuard, PoisonError,
        atomic::{AtomicBool, Ordering},
    },
};

#[native_module("lumilio-desktop")]
fn native(registry: &mut Registry) {
    registry.module::<LocalServer>();
}

/// The process's one server. Whoever starts or stops it holds the lock.
static SERVER: Mutex<Option<Server>> = Mutex::new(None);
/// Set while a stop waits for a start to give up.
static STOPPING: AtomicBool = AtomicBool::new(false);

fn server() -> MutexGuard<'static, Option<Server>> {
    SERVER.lock().unwrap_or_else(PoisonError::into_inner)
}

/// This computer's own server.
#[module]
pub struct LocalServer;

#[module]
impl LocalServer {
    /// Starts the server and resolves with its loopback port once it is
    /// ready; at once when it already runs.
    pub async fn start() -> Result<u32, String> {
        let config = config()?;
        blocking(move || {
            // The server makes its Storage Location, not the folder around it.
            if let Some(pictures) = config.storage.parent() {
                std::fs::create_dir_all(pictures).map_err(|error| format!("{}: {error}", pictures.display()))?;
            }
            let mut slot = server();
            if let Some(running) = slot.as_mut()
                && running.is_running()
            {
                return Ok(running.port().into());
            }
            *slot = None;
            let started = Server::start(&config, &STOPPING).map_err(|error| error.to_string())?;
            Ok(slot.insert(started).port().into())
        })
        .await
        .map_err(|error| error.to_string())?
    }

    /// Stops the server, a starting one included. Resolves once it has
    /// ended: false when it had to be killed.
    pub async fn stop() -> Result<bool, String> {
        blocking(|| {
            STOPPING.store(true, Ordering::Relaxed);
            let running = server().take();
            STOPPING.store(false, Ordering::Relaxed);
            running.is_none_or(Server::stop)
        })
        .await
        .map_err(|error| error.to_string())
    }
}

/// The released app's id, the last part of its data directory.
const APP_ID: &str = "photos.lumilio.app";

fn is_released(data: &Path) -> bool {
    data.ends_with(APP_ID)
}

/// How the server encodes video: as its profile says, and on the CPU in an app
/// packaged under another id, so a test run never drives the machine's video
/// hardware.
fn hardware_accel(data: &Path) -> Option<&'static str> {
    if is_released(data) { None } else { Some("none") }
}

/// Where originals go: the user's Pictures folder. An app packaged under
/// another id (`task desktop:sandbox`) keeps them in its own data directory, so
/// it never opens the user's library.
fn storage(data: &Path, user: &Path) -> PathBuf {
    let around = if is_released(data) { user.join("Pictures") } else { data.into() };
    around.join("Lumilio Photos")
}

fn config() -> Result<Config, String> {
    let app = std::env::current_exe().map_err(|error| error.to_string())?;
    let data = nsh_core::data_dir().ok_or("no data directory")?;
    let resources = app.parent().and_then(|dir| dir.parent()).map(|contents| contents.join("Resources"));
    let user = std::env::home_dir().ok_or("no home directory")?;
    Ok(Config {
        program: app.with_file_name(format!("lumilio-server{}", std::env::consts::EXE_SUFFIX)),
        home: data.join("server"),
        storage: storage(&data, &user),
        hardware_accel: hardware_accel(&data),
        // Where Homebrew links exiftool, ffmpeg and ffprobe.
        tool_dirs: if cfg!(target_os = "macos") { ["/opt/homebrew/bin", "/usr/local/bin"].map(PathBuf::from).into() } else { vec![] },
        vips_home: resources.filter(|dir| dir.join("lib").is_dir()),
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_the_released_app_uses_the_pictures_folder() {
        let user = Path::new("/home/ann");
        assert_eq!(storage(Path::new("/data/photos.lumilio.app"), user), Path::new("/home/ann/Pictures/Lumilio Photos"));
        assert_eq!(
            storage(Path::new("/data/photos.lumilio.app.sandbox"), user),
            Path::new("/data/photos.lumilio.app.sandbox/Lumilio Photos")
        );
    }

    #[test]
    fn only_the_released_app_uses_the_video_hardware() {
        assert_eq!(hardware_accel(Path::new("/data/photos.lumilio.app")), None);
        assert_eq!(hardware_accel(Path::new("/data/photos.lumilio.app.sandbox")), Some("none"));
    }
}
