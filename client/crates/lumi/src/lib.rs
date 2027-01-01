//! Lumi on this computer, which runs the inference node `lumid` for Photos.
//! Lumi is the user's own installation in their home directory: this app
//! installs it with Lumi's installer and then drives its `lumi` command, as the
//! user can in a terminal. `lumid` is a daemon of its own and never a child of
//! this process. Every function blocks.
use serde::Deserialize;
use std::{
    env, fmt,
    fs::{self, File},
    io,
    path::{Path, PathBuf},
    process::{Command, ExitStatus, Stdio},
    sync::atomic::{AtomicU32, Ordering},
};

/// Where Lumi's releases and its installer are.
const RELEASES: &str = "https://lumi.lumilio.org";
/// Where an installation apart from the user's listens, beside the user's own.
/// `lumid` serves inference at the first.
pub const APART_ADDR: &str = "127.0.0.1:50061";
const APART_CONTROL: &str = "127.0.0.1:50062";
/// Names another place, for Lumi's installer too.
const RELEASES_ENV: &str = "LUMI_DOWNLOAD_BASE";
#[cfg(windows)]
const CREATE_NO_WINDOW: u32 = 0x0800_0000;
/// How a program ends on a Windows without a library it was built with.
const DLL_NOT_FOUND: u32 = 0xc000_0135;

#[derive(Debug)]
pub enum Error {
    /// The command refused or failed; what it said.
    Said(String),
    /// A program could not be run, or a file not be used.
    Io { what: String, error: io::Error },
    /// An answer this version does not read.
    Unread(String),
    /// Windows lacks Microsoft's Visual C++ runtime, which Lumi needs to run.
    NoRuntime,
}

impl std::error::Error for Error {}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Said(text) => f.write_str(text),
            Self::Io { what, error } => write!(f, "{what}: {error}"),
            Self::NoRuntime => write!(f, "Lumi needs the Microsoft Visual C++ Redistributable"),
            Self::Unread(text) => write!(f, "lumi: an answer this app does not read: {text}"),
        }
    }
}

fn io_error(what: impl fmt::Display) -> impl FnOnce(io::Error) -> Error {
    let what = what.to_string();
    move |error| Error::Io { what, error }
}

/// An installation of Lumi, there or not.
pub struct Lumi {
    home: PathBuf,
    /// What `lumi` speaks, where it does: `en` or `zh-CN`. Most of its errors
    /// are in English.
    language: String,
    /// The home is the user's own, not one of a test run.
    own: bool,
}

/// What the user chose, from `lumi.toml`.
#[derive(Clone, Debug, PartialEq, Deserialize)]
pub struct Settings {
    /// Where models come from: `cn` or `other`.
    pub region: String,
    /// What runs them: `cpu`, `metal`, `cuda` or `vulkan`.
    pub runtime: String,
    /// Holds the models.
    pub cache_dir: PathBuf,
    pub capabilities: Capabilities,
}

#[derive(Clone, Debug, PartialEq, Deserialize)]
pub struct Capabilities {
    pub siglip: Siglip,
    pub face: Toggle,
    pub ocr: Toggle,
    pub bioclip: Toggle,
}

#[derive(Clone, Debug, PartialEq, Deserialize)]
pub struct Siglip {
    pub enabled: bool,
    pub model: String,
}

#[derive(Clone, Debug, PartialEq, Deserialize)]
pub struct Toggle {
    pub enabled: bool,
}

/// `lumid` as it runs; every field but `running` is empty while it does not.
#[derive(Clone, Debug, Default, PartialEq, Deserialize)]
#[serde(default)]
pub struct Status {
    pub running: bool,
    pub version: Option<String>,
    /// `starting`, `ready`, `failed` or `stopping`.
    pub phase: Option<String>,
    pub error: Option<String>,
    pub models: Vec<Model>,
}

#[derive(Clone, Debug, PartialEq, Deserialize)]
pub struct Model {
    pub id: String,
    /// `siglip`, `face`, `ocr` or `bioclip`.
    pub capability: Option<String>,
    /// `downloading`, `loading`, `warming_up`, `ready` or `failed`.
    pub phase: String,
    pub error: Option<String>,
    pub download: Option<Download>,
}

#[derive(Clone, Debug, PartialEq, Deserialize)]
pub struct Download {
    pub bytes_done: u64,
    pub bytes_total: Option<u64>,
}

/// What a change would do, before it is made.
#[derive(Clone, Debug, PartialEq, Deserialize)]
pub struct Plan {
    /// Nothing would change.
    pub unchanged: bool,
    /// The capabilities that would be on.
    pub enabled: Vec<String>,
    pub download_bytes: u64,
    pub memory_bytes: u64,
    /// Photos would have to rebuild its semantic index.
    #[serde(default, deserialize_with = "present")]
    pub reindex: bool,
    #[serde(default)]
    pub checks: Vec<Check>,
}

#[derive(Clone, Debug, PartialEq, Deserialize)]
pub struct Check {
    /// `unsafe_cache`, `disk_full`, `memory_high` or `firewall`.
    pub check: String,
    /// The change cannot be made.
    pub blocking: bool,
}

fn present<'de, D: serde::Deserializer<'de>>(value: D) -> Result<bool, D::Error> {
    Option::<serde::de::IgnoredAny>::deserialize(value).map(|value| value.is_some())
}

impl Lumi {
    /// The user's installation, where Lumi's own installer puts it.
    pub fn of_user(language: String) -> Option<Self> {
        let home = env::var_os("LUMI_HOME").map(PathBuf::from).or_else(|| Some(env::home_dir()?.join(".lumi")))?;
        Some(Self { home, language, own: true })
    }

    /// An installation in `home` that the user's terminal never hears of.
    pub fn apart(home: PathBuf, language: String) -> Self {
        Self { home, language, own: false }
    }

    /// The `lumi` command; `None` when Lumi is not installed.
    fn program(&self) -> Option<PathBuf> {
        let name = format!("lumi{}", env::consts::EXE_SUFFIX);
        let installed = self.home.join("bin").join(&name);
        if installed.is_file() {
            return Some(installed);
        }
        // One the user put elsewhere, when this process knows of it.
        let path = env::var_os("PATH").filter(|_| self.own)?;
        env::split_paths(&path).map(|dir| dir.join(&name)).find(|path| path.is_file())
    }

    pub fn is_installed(&self) -> bool {
        self.program().is_some()
    }

    /// Runs Lumi's own installer, which downloads the newest release, checks
    /// it and puts `lumi` and `lumid` into the user's home directory. `scratch`
    /// is a directory of the app's own.
    pub fn install(&self, scratch: &Path) -> Result<(), Error> {
        let releases = env::var(RELEASES_ENV).unwrap_or_else(|_| RELEASES.into());
        let mut installer = installer(&releases, scratch)?;
        installer.env("LUMI_INSTALL_DIR", self.home.join("bin"));
        if !self.own {
            installer.env("LUMI_NO_MODIFY_PATH", "1");
        }
        let done = said(&mut installer, "Lumi's installer");
        let _ = fs::remove_file(scratch.join(SCRIPT));
        done.map(drop)
    }

    /// What the user chose; `None` before Lumi is set up.
    pub fn settings(&self) -> Result<Option<Settings>, Error> {
        let path = self.home.join("lumi.toml");
        let text = match fs::read_to_string(&path) {
            Ok(text) => text,
            Err(error) if error.kind() == io::ErrorKind::NotFound => return Ok(None),
            Err(error) => return Err(io_error(path.display())(error)),
        };
        toml::from_str(&text).map(Some).map_err(|error| Error::Unread(error.to_string()))
    }

    pub fn status(&self) -> Result<Status, Error> {
        let output = self.lumi(&["status", "--json"])?;
        serde_json::from_str(output.trim()).map_err(|error| Error::Unread(error.to_string()))
    }

    pub fn start(&self) -> Result<(), Error> {
        self.lumi(&["start", "--no-wait"]).map(drop)
    }

    pub fn stop(&self) -> Result<(), Error> {
        self.lumi(&["stop"]).map(drop)
    }

    /// The last `lines` of `lumid`'s log.
    pub fn logs(&self, lines: u32) -> Result<String, Error> {
        self.lumi(&["logs", "--lines", &lines.to_string()])
    }

    /// Installs the newest release, and starts a `lumid` that ran on it. Lumi
    /// goes back to the one before when that does not start.
    pub fn update(&self) -> Result<(), Error> {
        self.lumi(&["update", "--yes", "--no-wait"]).map(drop)
    }

    /// What `lumi apply` with `changes` would do. Without a terminal to ask on
    /// and without `--yes`, it says so and changes nothing.
    pub fn plan(&self, changes: &[String]) -> Result<Plan, Error> {
        let output = self.run(&self.change("--no-start", &[], changes))?;
        let plan = output.stdout.lines().find_map(|line| {
            let value: serde_json::Value = serde_json::from_str(line).ok()?;
            (value["event"] == "plan").then_some(value)
        });
        match plan {
            Some(plan) => serde_json::from_value(plan).map_err(|error| Error::Unread(error.to_string())),
            None => Err(failure(&output)),
        }
    }

    /// Changes the settings and, with `start`, starts `lumid` on them, or
    /// starts it again. Lumi goes back to the settings before when it does not
    /// start.
    pub fn apply(&self, changes: &[String], start: bool) -> Result<(), Error> {
        let how = if start { "--no-wait" } else { "--no-start" };
        self.lumi(&self.change(how, &["--yes"], changes)).map(drop)
    }

    /// The output of a `lumi` command that succeeded.
    fn lumi(&self, arguments: &[&str]) -> Result<String, Error> {
        let output = self.run(arguments)?;
        if output.status.success() { Ok(output.stdout) } else { Err(failure(&output)) }
    }

    /// The arguments of `lumi apply`.
    fn change<'a>(&self, how: &'a str, more: &[&'a str], changes: &'a [String]) -> Vec<&'a str> {
        let apart: &[&str] = if self.own { &[] } else { &["--inference-addr", APART_ADDR, "--control-addr", APART_CONTROL, "--discovery", "off"] };
        ["apply", "--json", how].into_iter().chain(more.iter().chain(apart).copied()).chain(changes.iter().map(String::as_str)).collect()
    }

    fn run(&self, arguments: &[&str]) -> Result<Output, Error> {
        let program = self.program().ok_or_else(|| Error::Said("Lumi is not installed".into()))?;
        output(Command::new(&program).arg("--home").arg(&self.home).args(["--lang", &self.language]).args(arguments), &program.display().to_string())
    }
}

/// The installer's script in the app's scratch directory.
const SCRIPT: &str = "lumi-install.sh";

/// The installer for a shell, fetched first: into a file and not through a
/// pipe into the shell, so half a script is never run.
#[cfg(not(windows))]
fn installer(releases: &str, scratch: &Path) -> Result<Command, Error> {
    fs::create_dir_all(scratch).map_err(io_error(scratch.display()))?;
    let script = scratch.join(SCRIPT);
    let url = format!("{releases}/install.sh");
    let mut curl = Command::new("curl");
    curl.args(["-fsSL", "--retry", "3", "--connect-timeout", "20", "--speed-limit", "1", "--speed-time", "60", "--output"]).arg(&script).arg(&url);
    if let Err(error) = said(&mut curl, "curl") {
        let _ = fs::remove_file(&script);
        return Err(error);
    }
    let mut installer = Command::new("/bin/sh");
    installer.arg(&script);
    Ok(installer)
}

/// The installer for PowerShell, run as Lumi's own instructions do: it is
/// fetched whole before any of it runs.
#[cfg(windows)]
fn installer(releases: &str, _: &Path) -> Result<Command, Error> {
    // Only the message of an error, and that in UTF-8.
    const RUN: &str = "$ErrorActionPreference = 'Stop'; [Console]::OutputEncoding = New-Object Text.UTF8Encoding $false; \
        try { Invoke-RestMethod -UseBasicParsing -TimeoutSec 60 $env:LUMILIO_LUMI_INSTALLER | Invoke-Expression } \
        catch { [Console]::Error.WriteLine($_.Exception.Message); exit 1 }";
    let system = env::var_os("SystemRoot").map_or_else(|| PathBuf::from(r"C:\Windows"), PathBuf::from);
    let mut installer = Command::new(system.join(r"System32\WindowsPowerShell\v1.0\powershell.exe"));
    // By default Windows runs no script, those of its own modules that the
    // installer uses among them.
    installer.args(["-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", RUN]).env("LUMILIO_LUMI_INSTALLER", format!("{releases}/install.ps1"));
    // The modules of a newer PowerShell that started the app do not load here.
    installer.env_remove("PSModulePath");
    Ok(installer)
}

/// What a command that ended wrote.
struct Output {
    status: ExitStatus,
    stdout: String,
    stderr: String,
}

/// Runs a command to its end, which it reaches without this app, too: a change
/// has `lumid` stopped for a while, and a `lumi` that wrote into a pipe nobody
/// reads any more would leave it so. It writes into files, and is in no group a
/// signal to the app reaches or, on Windows, in a console of its own that has
/// no window.
fn output(command: &mut Command, what: &str) -> Result<Output, Error> {
    static NEXT: AtomicU32 = AtomicU32::new(0);
    let name = format!("lumilio-lumi-{}-{}", std::process::id(), NEXT.fetch_add(1, Ordering::Relaxed));
    let files = ["out", "err"].map(|kind| env::temp_dir().join(format!("{name}.{kind}")));
    let mut run = || {
        #[cfg(unix)]
        std::os::unix::process::CommandExt::process_group(command, 0);
        #[cfg(windows)]
        {
            std::os::windows::process::CommandExt::creation_flags(command, CREATE_NO_WINDOW);
            windows::keep_own_streams();
        }
        let status = command.stdin(Stdio::null()).stdout(File::create(&files[0])?).stderr(File::create(&files[1])?).status()?;
        let [stdout, stderr] = [fs::read(&files[0])?, fs::read(&files[1])?].map(|bytes| String::from_utf8_lossy(&bytes).into_owned());
        Ok(Output { status, stdout, stderr })
    };
    let done = run().map_err(io_error(what));
    for file in &files {
        let _ = fs::remove_file(file);
    }
    done
}

#[cfg(windows)]
mod windows {
    /// Windows gives a new process every handle that may be inherited, and
    /// `lumi` passes them on to `lumid`. With this process's own streams among
    /// them, whoever reads those would wait for as long as `lumid` runs. What
    /// a process is meant to inherit, the standard library copies for it.
    pub fn keep_own_streams() {
        for stream in STREAMS {
            // SAFETY: a handle of this process, or none, which fails.
            unsafe { SetHandleInformation(GetStdHandle(stream), HANDLE_FLAG_INHERIT, 0) };
        }
    }

    /// Input, output and errors, from `winbase.h`.
    const STREAMS: [u32; 3] = [-10_i32 as u32, -11_i32 as u32, -12_i32 as u32];
    const HANDLE_FLAG_INHERIT: u32 = 1;

    #[link(name = "kernel32")]
    unsafe extern "system" {
        fn GetStdHandle(stream: u32) -> isize;
        fn SetHandleInformation(handle: isize, mask: u32, flags: u32) -> i32;
    }
}

fn said(command: &mut Command, what: &str) -> Result<Output, Error> {
    let output = output(command, what)?;
    if output.status.success() { Ok(output) } else { Err(failure(&output)) }
}

/// Why a command failed: the last thing it said.
fn failure(output: &Output) -> Error {
    if output.status.code().map(|code| code as u32) == Some(DLL_NOT_FOUND) {
        return Error::NoRuntime;
    }
    let text = output.stderr.trim();
    let text = text.strip_prefix("lumi: ").unwrap_or(text);
    Error::Said(if text.is_empty() { output.status.to_string() } else { text.to_owned() })
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::{
        io::{Read, Write},
        net::TcpListener,
    };

    /// A home directory of its own for one test, removed with it.
    struct Home(PathBuf);

    impl Home {
        fn new() -> Self {
            static NEXT: AtomicU32 = AtomicU32::new(0);
            let path = env::temp_dir().join(format!("lumi-{}-{}", std::process::id(), NEXT.fetch_add(1, Ordering::Relaxed)));
            fs::create_dir_all(path.join("bin")).unwrap();
            Self(path)
        }
    }

    impl Drop for Home {
        fn drop(&mut self) {
            let _ = fs::remove_dir_all(&self.0);
        }
    }

    #[test]
    fn nothing_is_there_before_lumi_is_installed() {
        let home = Home::new();
        let lumi = Lumi::apart(home.0.clone(), "en".into());
        assert!(!lumi.is_installed());
        assert_eq!(lumi.settings().unwrap(), None);
    }

    #[cfg(not(windows))]
    const SCRIPT: &str = "echo ran $LUMI_NO_MODIFY_PATH > \"$LUMI_INSTALL_DIR/note\"\necho 'lumi: 磁盘已满' >&2\nexit 1\n";
    #[cfg(windows)]
    const SCRIPT: &str = "[IO.File]::WriteAllText(\"$env:LUMI_INSTALL_DIR\\note\", \"ran $env:LUMI_NO_MODIFY_PATH`n\")\nthrow \"磁盘已满\"\n";

    /// A release site whose installer notes what it was told, and then fails.
    #[test]
    fn the_official_installer_is_fetched_and_run() {
        let home = Home::new();
        let listener = TcpListener::bind("127.0.0.1:0").unwrap();
        let site = format!("http://{}", listener.local_addr().unwrap());
        let asked = std::thread::spawn(move || {
            let (mut stream, _) = listener.accept().unwrap();
            let mut request = Vec::new();
            let mut byte = [0; 1];
            while !request.ends_with(b"\r\n\r\n") {
                stream.read_exact(&mut byte).unwrap();
                request.push(byte[0]);
            }
            write!(stream, "HTTP/1.1 200 OK\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{SCRIPT}", SCRIPT.len()).unwrap();
            String::from_utf8(request).unwrap()
        });
        let scratch = home.0.join("scratch");
        // SAFETY: no other test reads or sets this variable.
        unsafe { env::set_var(RELEASES_ENV, &site) };
        let done = Lumi::apart(home.0.clone(), "en".into()).install(&scratch);
        unsafe { env::remove_var(RELEASES_ENV) };
        assert_eq!(done.unwrap_err().to_string(), "磁盘已满");
        let script = if cfg!(windows) { "GET /install.ps1 " } else { "GET /install.sh " };
        assert!(asked.join().unwrap().starts_with(script));
        assert_eq!(fs::read_to_string(home.0.join("bin/note")).unwrap(), "ran 1\n");
        assert_eq!(fs::read_dir(scratch).map_or(0, Iterator::count), 0, "the script is gone");
    }

    #[test]
    fn settings_come_from_lumi_toml() {
        let home = Home::new();
        let toml = "schema_version = 1\nregion = \"cn\"\nruntime = \"metal\"\ncache_dir = \"/m\"\n\n[capabilities.siglip]\nenabled = true\nmodel = \"siglip2-base-patch16-224\"\n\n[capabilities.face]\nenabled = true\n\n[capabilities.ocr]\nenabled = false\n\n[capabilities.bioclip]\nenabled = false\ndataset = \"TreeOfLife200MCore\"\n\n[network]\ndiscovery = true\n";
        fs::write(home.0.join("lumi.toml"), toml).unwrap();
        let settings = Lumi::apart(home.0.clone(), "en".into()).settings().unwrap().unwrap();
        assert_eq!((settings.region.as_str(), settings.runtime.as_str()), ("cn", "metal"));
        assert!(settings.capabilities.face.enabled && !settings.capabilities.ocr.enabled);
    }

    /// With a `lumi` that is a shell script.
    #[cfg(unix)]
    mod commands {
        use super::*;
        use std::os::unix::fs::PermissionsExt;

        /// An installation whose `lumi` runs `script`. `cp` writes the program:
        /// a child another test is forking would inherit the handle, and Linux
        /// refuses to run a file open for writing.
        fn installed(script: &str) -> (Home, Lumi) {
            let home = Home::new();
            let (draft, program) = (home.0.join("draft"), home.0.join("bin/lumi"));
            fs::write(&draft, format!("#!/bin/sh\n{script}\n")).unwrap();
            assert!(Command::new("cp").arg(&draft).arg(&program).status().unwrap().success());
            fs::set_permissions(&program, fs::Permissions::from_mode(0o755)).unwrap();
            let lumi = Lumi { home: home.0.clone(), language: "en".into(), own: true };
            (home, lumi)
        }

        #[test]
        fn status_is_what_lumi_says() {
            let json = r#"{"running":true,"pid":7,"instance_id":"i","version":"0.1.4","phase":"ready","error":null,"uptime_seconds":3,"models":[{"id":"pp-ocrv6-tiny","revision":"v2","capability":"ocr","phase":"downloading","backend":"metal","error":null,"download":{"bytes_done":5,"bytes_total":53}}]}"#;
            let (_home, lumi) = installed(&format!("echo \"$*\" > \"$2/args\"; echo '{json}'"));
            let status = lumi.status().unwrap();
            assert!(status.running);
            assert_eq!(status.models[0].download, Some(Download { bytes_done: 5, bytes_total: Some(53) }));
            assert!(fs::read_to_string(lumi.home.join("args")).unwrap().ends_with(" status --json\n"));

            let (_home, lumi) = installed(r#"echo '{"running":false}'"#);
            assert_eq!(lumi.status().unwrap(), Status::default());
        }

        #[test]
        fn a_plan_is_read_though_lumi_then_asks_for_a_terminal() {
            let plan = r#"{"event":"plan","unchanged":false,"enabled":["siglip","ocr"],"added":["ocr"],"removed":[],"reindex":{"from":"a","to":"b"},"disk_bytes":9,"download_bytes":7,"memory_bytes":8,"reclaimable_bytes":0,"checks":[{"check":"disk_full","blocking":true,"detail":{"needed":1,"free":0}}]}"#;
            let (_home, lumi) = installed(&format!("echo '{plan}'; echo 'lumi: Apply these changes? Pass --yes' >&2; exit 2"));
            let plan = lumi.plan(&["--enable=ocr".into()]).unwrap();
            assert!(plan.reindex && !plan.unchanged);
            assert_eq!((plan.download_bytes, plan.memory_bytes), (7, 8));
            assert_eq!(plan.checks, [Check { check: "disk_full".into(), blocking: true }]);

            let (_home, lumi) = installed("echo 'lumi: enable at least one capability' >&2; exit 2");
            assert_eq!(lumi.plan(&["--disable=ocr".into()]).unwrap_err().to_string(), "enable at least one capability");
        }

        #[test]
        fn a_change_starts_lumid_only_when_asked_to() {
            let (_home, lumi) = installed("echo \"$*\" >> \"$2/args\"");
            lumi.apply(&["--enable=ocr".into()], true).unwrap();
            lumi.apply(&["--region=cn".into()], false).unwrap();
            let args = fs::read_to_string(lumi.home.join("args")).unwrap();
            let home = lumi.home.display();
            assert_eq!(args, format!("--home {home} --lang en apply --json --no-wait --yes --enable=ocr\n--home {home} --lang en apply --json --no-start --yes --region=cn\n"));
        }

        #[test]
        fn an_installation_apart_listens_beside_the_users() {
            let (home, _) = installed("echo \"$*\" >> \"$2/args\"");
            Lumi::apart(home.0.clone(), "en".into()).apply(&[], false).unwrap();
            let args = fs::read_to_string(home.0.join("args")).unwrap();
            assert!(args.ends_with(" apply --json --no-start --yes --inference-addr 127.0.0.1:50061 --control-addr 127.0.0.1:50062 --discovery off\n"), "{args}");
        }
    }
}
