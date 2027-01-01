//! What the desktop app does natively: runs the `lumilio-server` packaged
//! beside its own executable, and picks the folders it is asked for.
use nsh_core::{element::pick_paths, file_dialog::OpenDialog, prelude::*};
use server_process::{Config, Host, HostError, Server};
use std::{
    path::{Path, PathBuf},
    sync::{
        Mutex, MutexGuard, PoisonError,
        atomic::{AtomicBool, Ordering},
    },
    time::Duration,
};

#[native_module("lumilio-desktop")]
fn native(registry: &mut Registry) {
    registry.module::<LocalServer>().module::<Folders>();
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

/// Before the server is asked again after it gave no answer.
const AGAIN: Duration = Duration::from_secs(2);

/// Someone asks this computer's server for a folder on this computer.
#[derive(Clone, Debug, PartialEq, JsObject)]
pub struct FolderTask {
    /// Names it.
    pub id: String,
    /// The key its requester made it under.
    pub request_id: String,
    /// Goes back with the folder: the answer is to what was shown.
    pub nonce: String,
    /// `authorize_storage_location`, `open_repository`,
    /// `locate_storage_location` or `locate_repository`.
    pub kind: String,
    /// Who asks; empty when the account is gone.
    pub actor: String,
    /// What the requester calls the new Storage Location; empty when nothing.
    pub name: String,
    /// The Storage Location or Repository to find again; empty for the others.
    pub target: String,
}

/// The tasks that wait for a folder.
#[derive(Clone, Debug, PartialEq, JsObject)]
pub struct FolderTasks {
    /// Changes whenever the tasks do.
    pub version: f64,
    /// The oldest first.
    pub tasks: Vec<FolderTask>,
}

/// The folders this computer's server is asked for. The key to the server's
/// side of it stays in here.
#[module]
pub struct Folders;

#[module]
impl Folders {
    /// The tasks that wait for a folder, oldest first. At once without `seen`;
    /// with the version they were last read at, once they have changed, or the
    /// same again after a while. None when the server no longer runs.
    pub async fn waiting(seen: Option<f64>) -> Result<Option<FolderTasks>, String> {
        while let Some(host) = blocking(running).await.map_err(text)? {
            match blocking(move || host.tasks(seen.map(|version| version as u64))).await.map_err(text)? {
                Ok(Some(found)) => return Ok(Some(FolderTasks { version: found.version as f64, tasks: found.tasks.into_iter().map(task).collect() })),
                // It is stopping, or does not answer: whether it still runs
                // decides.
                Ok(None) | Err(HostError::Failed(_)) => timer(AGAIN).await,
                Err(refused) => return Err(text(refused)),
            }
        }
        Ok(None)
    }

    /// Asks for one folder, in a dialog called `title` whose button says
    /// `button`. None when the user chooses none.
    pub async fn choose(title: String, button: String) -> Result<Option<String>, String> {
        let Some(path) = pick_paths(OpenDialog::folders().title(title).button_label(button)).await?.and_then(|paths| paths.into_iter().next()) else {
            return Ok(None);
        };
        path.into_os_string().into_string().map(Some).map_err(|path| format!("{}: not a name the server can read", path.display()))
    }

    /// Gives the server the folder picked for a task; resolves with how the
    /// task stands then.
    pub async fn approve(id: String, nonce: String, folder: String) -> Result<String, String> {
        blocking(move || host()?.approve(&id, &nonce, &folder).map_err(text)).await.map_err(text)?
    }

    /// Tells the server that nobody picks a folder for a task.
    pub async fn decline(id: String) -> Result<(), String> {
        blocking(move || host()?.decline(&id).map_err(text)).await.map_err(text)?
    }
}

fn running() -> Option<Host> {
    let mut slot = server();
    let server = slot.as_mut()?;
    server.is_running().then(|| server.host())
}

fn host() -> Result<Host, String> {
    running().ok_or_else(|| "this computer's server does not run".into())
}

fn task(task: server_process::FolderTask) -> FolderTask {
    let server_process::FolderTask { id, request_id, nonce, kind, actor, name, target } = task;
    FolderTask { id, request_id, nonce, kind, actor, name, target }
}

fn text(error: impl std::fmt::Display) -> String {
    error.to_string()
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
