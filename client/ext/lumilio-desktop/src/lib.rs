//! What the desktop app does natively: runs the `lumilio-server` packaged
//! beside its own executable, does the mDNS for it, picks the folders it is
//! asked for, and installs and controls Lumi.
mod discovery;
mod lumi;

use discovery::Discovery;
use nsh_core::{element::pick_paths, file_dialog::OpenDialog, prelude::*};
use server_process::{Awake, Config, Host, Refusal, Server, allow_lan, lan_address};
use std::{
    path::{Path, PathBuf},
    sync::{
        Mutex, MutexGuard, Once, PoisonError,
        atomic::{AtomicBool, Ordering},
    },
    time::Duration,
};

#[native_module("lumilio-desktop")]
fn native(registry: &mut Registry) {
    registry.module::<LocalServer>().module::<Folders>().module::<lumi::Lumi>();
}

/// The process's one server. Whoever starts or stops it holds the lock.
static SERVER: Mutex<Option<Running>> = Mutex::new(None);
/// Set while a stop waits for a start to give up.
static STOPPING: AtomicBool = AtomicBool::new(false);

struct Running {
    discovery: Option<Discovery>,
    server: Server,
    /// Where its originals are.
    storage: PathBuf,
}

impl Running {
    /// Whether the server still runs. One that ended by itself is not announced
    /// any longer.
    fn is_running(&mut self) -> bool {
        let runs = self.server.is_running();
        if !runs {
            self.discovery = None;
        }
        runs
    }

    /// Whether the server ended by itself. The local network hears first that
    /// it goes.
    fn stop(mut self) -> bool {
        self.discovery = None;
        self.server.stop()
    }
}

fn server() -> MutexGuard<'static, Option<Running>> {
    SERVER.lock().unwrap_or_else(PoisonError::into_inner)
}

/// What the user set for this computer's server.
#[derive(Clone, Debug, Default, PartialEq, JsObject)]
pub struct LocalServerSettings {
    /// The Default Storage Location; none is a folder in the user's Pictures.
    pub storage: Option<String>,
    /// Whether the local network reaches the server, too.
    pub lan: bool,
    /// `host:port` of Lumi nodes the server does not find by itself.
    pub lumen_nodes: Vec<String>,
}

/// This computer's server as it runs.
#[derive(Clone, Debug, PartialEq, JsObject)]
pub struct LocalServerState {
    /// The Default Storage Location.
    pub storage: String,
    /// This computer's address in its local network; none while it has none.
    pub address: Option<String>,
}

/// This computer's own server.
#[module]
pub struct LocalServer;

#[module]
impl LocalServer {
    /// Starts the server and resolves with its port once it is ready; at once
    /// when it already runs.
    pub async fn start(settings: LocalServerSettings) -> Result<u32, String> {
        let by_default = settings.storage.is_none();
        let config = config(settings)?;
        blocking(move || {
            // The server makes the default folder, not the one around it. Around
            // a chosen one may be a disk that is not there now.
            if by_default && let Some(pictures) = config.storage.parent() {
                std::fs::create_dir_all(pictures).map_err(|error| format!("{}: {error}", pictures.display()))?;
            }
            let mut slot = server();
            if let Some(running) = slot.as_mut()
                && running.is_running()
            {
                return Ok(running.server.port().into());
            }
            *slot = None;
            let server = Server::start(&config, &STOPPING).map_err(|error| error.to_string())?;
            let port = server.port();
            let discovery = config.external_mdns.then(|| Discovery::start(server.host(), &config.home, config.lan.then_some(port)));
            *slot = Some(Running { discovery, server, storage: config.storage });
            static AWAKE: Once = Once::new();
            AWAKE.call_once(|| drop(std::thread::spawn(keep_awake)));
            Ok(port.into())
        })
        .await
        .map_err(|error| error.to_string())?
    }

    /// Makes sure that this computer's firewall lets the local network reach the
    /// server; false when the user declines what the system asks for that.
    pub async fn allow_lan() -> Result<bool, String> {
        blocking(|| match allow_lan(&package()?.program()) {
            Ok(()) => Ok(true),
            Err(Refusal::Declined) => Ok(false),
            Err(refusal) => Err(refusal.to_string()),
        })
        .await
        .map_err(text)?
    }

    /// Stops the server, a starting one included. Resolves once it has
    /// ended: false when it had to be killed.
    pub async fn stop() -> Result<bool, String> {
        blocking(|| {
            STOPPING.store(true, Ordering::Relaxed);
            let running = server().take();
            STOPPING.store(false, Ordering::Relaxed);
            running.is_none_or(Running::stop)
        })
        .await
        .map_err(|error| error.to_string())
    }

    /// What the server said last, once after it has ended by itself: nothing
    /// of one that [`LocalServer::stop`] ends.
    pub async fn ended() -> Result<Option<String>, String> {
        blocking(ended).await.map_err(text)
    }

    /// The server as it runs now; none when it does not.
    pub async fn state() -> Result<Option<LocalServerState>, String> {
        blocking(|| {
            let mut slot = server();
            let running = slot.as_mut()?;
            running.is_running().then(|| LocalServerState { storage: running.storage.display().to_string(), address: lan_address().map(|ip| ip.to_string()) })
        })
        .await
        .map_err(text)
    }

    /// Shows the folder of the server's logs in the system's file manager.
    pub async fn reveal_logs() -> Result<(), String> {
        let logs = home()?.join("state").join("logs");
        reveal_path(logs.to_str().ok_or_else(|| format!("{}: not a name", logs.display()))?).await.map_err(text)
    }
}

fn ended() -> Option<String> {
    let mut slot = server();
    let why = match slot.as_mut()?.server.ended() {
        Ok(None) => return None,
        Ok(Some(why)) | Err(why) => why.to_string(),
    };
    *slot = None;
    Some(why)
}

/// How often the server is asked whether it works.
const ASK: Duration = Duration::from_secs(30);

/// Runs for as long as the app does.
fn keep_awake() {
    let mut awake = Awake::default();
    loop {
        awake.note(running().is_some_and(|host| host.working().unwrap_or(false)));
        std::thread::sleep(ASK);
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
                // It is stopping, or cannot answer now: whether it still runs
                // decides.
                Ok(None) | Err(_) => timer(AGAIN).await,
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
    let running = slot.as_mut()?;
    running.is_running().then(|| running.server.host())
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

fn data_dir() -> Result<PathBuf, String> {
    nsh_core::data_dir().ok_or_else(|| "no data directory".into())
}

/// The manifest, the server's state and its error output.
fn home() -> Result<PathBuf, String> {
    Ok(data_dir()?.join("server"))
}

/// Where the package has the server and what it runs and loads.
struct Package {
    server: PathBuf,
    /// Hold exiftool, ffmpeg and ffprobe.
    tools: Vec<PathBuf>,
    /// Holds `lib/`.
    libraries: PathBuf,
}

impl Package {
    fn of(app: &Path) -> Option<Self> {
        let around = app.parent()?;
        if cfg!(windows) {
            // All in a directory of its own, since the libraries are many files.
            let libraries = around.join("lumilio-server");
            let server = libraries.join("bin");
            return Some(Self { tools: vec![server.clone()], server, libraries });
        }
        // The bundle's, on macOS.
        let contents = around.parent()?;
        let tools = if cfg!(target_os = "macos") { ["Helpers", "Resources/exiftool"].map(|dir| contents.join(dir)).into() } else { vec![] };
        Some(Self { server: around.into(), tools, libraries: contents.join("Resources") })
    }

    fn program(&self) -> PathBuf {
        self.server.join(format!("lumilio-server{}", std::env::consts::EXE_SUFFIX))
    }
}

fn package() -> Result<Package, String> {
    let app = std::env::current_exe().map_err(text)?;
    Package::of(&app).ok_or_else(|| "no directory of the app".into())
}

fn config(settings: LocalServerSettings) -> Result<Config, String> {
    let package = package()?;
    let data = data_dir()?;
    let user = std::env::home_dir().ok_or("no home directory")?;
    let mut lumen_nodes = settings.lumen_nodes;
    if !is_released(&data) {
        lumen_nodes.push(::lumi::APART_ADDR.into());
    }
    Ok(Config {
        program: package.program(),
        home: home()?,
        storage: settings.storage.map_or_else(|| storage(&data, &user), PathBuf::from),
        lan: settings.lan,
        lumen_nodes,
        external_mdns: bonjour::AVAILABLE,
        hardware_accel: hardware_accel(&data),
        tool_dirs: package.tools,
        vips_home: Some(package.libraries).filter(|dir| dir.join("lib").is_dir()),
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
