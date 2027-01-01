//! `lumilio-server` as a child process: write its manifest, start it, wait
//! until it answers, stop it. The server ends when its standard input
//! closes, so it never outlives this process, even one that is killed. Every
//! function blocks; a caller with a UI runs them on a thread of its own.
//! [`Host`] is what this process alone may ask the server.
mod awake;
mod firewall;
mod host;

pub use awake::Awake;
pub use firewall::{Refusal, allow_lan};
pub use host::{FolderTask, FolderTasks, Host, HostError, LumiNode};

use host::Token;
use std::{
    fmt, fs,
    io::{self, Read, Write},
    net::{IpAddr, Ipv4Addr, Ipv6Addr, SocketAddr, TcpListener, TcpStream, UdpSocket},
    path::{Path, PathBuf},
    process::{Child, Command, ExitStatus, Stdio},
    sync::atomic::{AtomicBool, Ordering},
    thread::sleep,
    time::{Duration, Instant},
};

/// The port a browser finds the server on, unless something else has it.
pub const DEFAULT_PORT: u16 = 6680;
/// The ports tried after the default one, in order.
const FALLBACK_PORTS: u16 = 20;
const POLL: Duration = Duration::from_millis(50);
/// A server whose app was killed needs a moment to release the port.
const PORT_RELEASE: Duration = Duration::from_secs(2);
const READY: Duration = Duration::from_secs(60);
/// Longer than the server's own shutdown deadline (10 s).
const STOP: Duration = Duration::from_secs(15);
const PROBE: Duration = Duration::from_secs(1);
/// The end of the server's error output shown when it fails to start.
const ERROR_TAIL: usize = 2000;
#[cfg(windows)]
const CREATE_NO_WINDOW: u32 = 0x0800_0000;

/// Where the server's program and files are.
pub struct Config {
    /// The `lumilio-server` program.
    pub program: PathBuf,
    /// Holds the manifest, the server's state and its error output.
    pub home: PathBuf,
    /// The Default Storage Location: originals.
    pub storage: PathBuf,
    /// Whether the local network reaches the server, too.
    pub lan: bool,
    /// Lumi nodes (`host:port`) the server does not find by itself.
    pub lumen_nodes: Vec<String>,
    /// Whether this process does the mDNS: the server does none, and learns
    /// the Lumi nodes from [`Host::lumi_nodes`].
    pub external_mdns: bool,
    /// Directories searched for exiftool, ffmpeg and ffprobe before `PATH`.
    pub tool_dirs: Vec<PathBuf>,
    /// Holds `lib/`, with the libvips modules, when the app carries the
    /// server's libraries.
    pub vips_home: Option<PathBuf>,
    /// The manifest's `transcode.hardware_accel`; `None` is the profile's.
    pub hardware_accel: Option<&'static str>,
}

#[derive(Debug)]
pub enum Error {
    /// No free port.
    NoPort,
    /// `config init` refused; its message.
    Manifest(String),
    /// The program or a file it needs could not be used.
    Io { what: String, error: io::Error },
    /// The server ended before it was ready; the end of its error output.
    Exited { status: ExitStatus, output: String },
    /// The server did not answer in time.
    TimedOut,
    /// The caller gave up waiting.
    Cancelled,
}

impl std::error::Error for Error {}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::NoPort => write!(f, "no free port from {DEFAULT_PORT} to {}", DEFAULT_PORT + FALLBACK_PORTS),
            Self::Manifest(message) => write!(f, "config init: {message}"),
            Self::Io { what, error } => write!(f, "{what}: {error}"),
            Self::Exited { status, output } if output.is_empty() => write!(f, "lumilio-server ended: {status}"),
            Self::Exited { status, output } => write!(f, "lumilio-server ended: {status}\n{output}"),
            Self::TimedOut => write!(f, "lumilio-server was not ready after {} s", READY.as_secs()),
            Self::Cancelled => write!(f, "cancelled"),
        }
    }
}

fn io_error(what: impl fmt::Display) -> impl FnOnce(io::Error) -> Error {
    let what = what.to_string();
    move |error| Error::Io { what, error }
}

/// A running server. Dropping it closes its standard input, which stops it;
/// [`Server::stop`] also waits.
pub struct Server {
    child: Child,
    port: u16,
    token: Token,
    /// Holds its error output.
    errors: PathBuf,
}

impl Server {
    /// Writes the manifest, starts the server and waits until it is ready or
    /// `cancelled` is set.
    pub fn start(config: &Config, cancelled: &AtomicBool) -> Result<Self, Error> {
        fs::create_dir_all(&config.home).map_err(io_error(config.home.display()))?;
        let port = free_port(listen_on(config.lan), DEFAULT_PORT, FALLBACK_PORTS, PORT_RELEASE).ok_or(Error::NoPort)?;
        let manifest = config.home.join("server.toml");
        write_manifest(config, port, &manifest)?;

        // Beside the log files the server writes itself.
        let logs = config.home.join("state").join("logs");
        fs::create_dir_all(&logs).map_err(io_error(logs.display()))?;
        let errors = logs.join("stderr.log");
        // What the one before said last may be why this one is started.
        let _ = fs::rename(&errors, logs.join("stderr.previous.log"));
        let stderr = fs::File::create(&errors).map_err(io_error(errors.display()))?;
        let token = Token::new().map_err(|error| Error::Io { what: "host token".into(), error: error.into() })?;
        let mut child = program(config)
            .arg("--config")
            .arg(&manifest)
            .args(["--exit-on-stdin-close", "--host-token-stdin"])
            .args(config.external_mdns.then_some("--mdns=external"))
            .stdin(Stdio::piped())
            // The server writes its own log files under `home`.
            .stdout(Stdio::null())
            .stderr(stderr)
            .spawn()
            .map_err(io_error(config.program.display()))?;
        // The first line of its standard input, which then stays open. A server
        // that has already ended takes none, and says why below.
        if let Some(stdin) = child.stdin.as_mut() {
            let _ = stdin.write_all(token.line().as_bytes());
        }
        let mut server = Self { child, port, token, errors };
        match server.wait_ready(cancelled) {
            Ok(()) => Ok(server),
            Err(error) => {
                server.stop();
                Err(error)
            }
        }
    }

    /// The port the server listens on.
    pub fn port(&self) -> u16 {
        self.port
    }

    /// What only this process may ask the server.
    pub fn host(&self) -> Host {
        Host::new(self.port, self.token.clone())
    }

    /// Whether the server still runs.
    pub fn is_running(&mut self) -> bool {
        matches!(self.child.try_wait(), Ok(None))
    }

    /// How the server ended by itself; `None` while it runs.
    pub fn ended(&mut self) -> Result<Option<Error>, Error> {
        let status = self.child.try_wait().map_err(io_error("lumilio-server"))?;
        Ok(status.map(|status| Error::Exited { status, output: tail(&self.errors) }))
    }

    fn wait_ready(&mut self, cancelled: &AtomicBool) -> Result<(), Error> {
        let deadline = Instant::now() + READY;
        loop {
            if let Some(ended) = self.ended()? {
                return Err(ended);
            }
            if is_ready(self.port) {
                return Ok(());
            }
            if cancelled.load(Ordering::Relaxed) {
                return Err(Error::Cancelled);
            }
            if Instant::now() >= deadline {
                return Err(Error::TimedOut);
            }
            sleep(POLL);
        }
    }

    /// Asks the server to end, waits for it, and kills it only when it does
    /// not end in time. Returns whether it ended by itself.
    pub fn stop(mut self) -> bool {
        drop(self.child.stdin.take());
        let deadline = Instant::now() + STOP;
        while Instant::now() < deadline {
            if !self.is_running() {
                return true;
            }
            sleep(POLL);
        }
        let _ = self.child.kill();
        let _ = self.child.wait();
        false
    }
}

fn program(config: &Config) -> Command {
    let mut command = Command::new(&config.program);
    command.env("PATH", search_path(&config.tool_dirs));
    // A program for the console gets a window of its own from one without.
    #[cfg(windows)]
    std::os::windows::process::CommandExt::creation_flags(&mut command, CREATE_NO_WINDOW);
    // libvips would otherwise load the modules of the installation it was
    // built in, and with them a second copy of itself.
    if let Some(home) = &config.vips_home {
        command.env("VIPSHOME", home);
    }
    command
}

/// The address the server listens on.
fn listen_on(lan: bool) -> Ipv4Addr {
    if lan { Ipv4Addr::UNSPECIFIED } else { Ipv4Addr::LOCALHOST }
}

/// This computer's address in its local network; `None` while it has none. It
/// is the one multicast leaves from: a VPN that takes all other traffic leaves
/// that to the network the computer is in. Nothing is sent.
pub fn lan_address() -> Option<Ipv4Addr> {
    let socket = UdpSocket::bind((Ipv4Addr::UNSPECIFIED, 0)).ok()?;
    socket.connect((Ipv4Addr::new(224, 0, 0, 251), 5353)).ok()?;
    match socket.local_addr().ok()?.ip() {
        IpAddr::V4(ip) if !ip.is_loopback() && !ip.is_unspecified() => Some(ip),
        _ => None,
    }
}

fn write_manifest(config: &Config, port: u16, manifest: &Path) -> Result<(), Error> {
    let mut command = program(config);
    command
        .args(["config", "init", "--force", "--profile", if config.lan { "desktop-lan-http" } else { "desktop-local" }])
        .arg("--listen")
        .arg(SocketAddr::from((listen_on(config.lan), port)).to_string())
        .arg("--state-dir")
        .arg(config.home.join("state"))
        .arg("--storage-dir")
        .arg(&config.storage)
        .arg("--output")
        .arg(manifest);
    for node in &config.lumen_nodes {
        command.args(["--lumen-node", node]);
    }
    if let Some(accel) = config.hardware_accel {
        command.args(["--hardware-accel", accel]);
    }
    let output = command.stdin(Stdio::null()).output().map_err(io_error(config.program.display()))?;
    if output.status.success() {
        return Ok(());
    }
    Err(Error::Manifest(String::from_utf8_lossy(&output.stderr).trim().to_owned()))
}

/// `first`, then this process's `PATH`.
fn search_path(first: &[PathBuf]) -> std::ffi::OsString {
    let path = std::env::var_os("PATH").unwrap_or_default();
    let dirs = first.iter().cloned().chain(std::env::split_paths(&path));
    std::env::join_paths(dirs).unwrap_or(path)
}

/// The first port of `address` from `first` nothing listens on. `first` gets
/// `patience` to become free.
fn free_port(address: Ipv4Addr, first: u16, more: u16, patience: Duration) -> Option<u16> {
    let deadline = Instant::now() + patience;
    loop {
        if is_free(address, first) {
            return Some(first);
        }
        if Instant::now() >= deadline {
            break;
        }
        sleep(POLL);
    }
    (first + 1..=first + more).find(|&port| is_free(address, port))
}

/// Whether `localhost:port` reaches nothing and `address` can be listened on.
/// A bind alone does not tell: macOS lets a loopback listener share the port of
/// one on every address, and a browser may try IPv6 first.
fn is_free(address: Ipv4Addr, port: u16) -> bool {
    // Windows's firewall asks the user about a program that listens beyond this
    // computer, and there a bind to every address tells no more.
    let address = if cfg!(windows) { Ipv4Addr::LOCALHOST } else { address };
    let answers = |address: SocketAddr| TcpStream::connect_timeout(&address, PROBE).is_ok();
    !answers((Ipv4Addr::LOCALHOST, port).into())
        && !answers((Ipv6Addr::LOCALHOST, port).into())
        && TcpListener::bind((address, port)).is_ok()
}

/// Whether the server on `port` answers its readiness route with 200.
fn is_ready(port: u16) -> bool {
    let ask = || -> io::Result<bool> {
        let mut stream = TcpStream::connect_timeout(&(Ipv4Addr::LOCALHOST, port).into(), PROBE)?;
        stream.set_read_timeout(Some(PROBE))?;
        stream.set_write_timeout(Some(PROBE))?;
        write!(stream, "GET /api/v1/health/ready HTTP/1.1\r\nHost: localhost:{port}\r\nConnection: close\r\n\r\n")?;
        let mut status = [0; 12];
        stream.read_exact(&mut status)?;
        Ok(status.starts_with(b"HTTP/1.") && status.ends_with(b" 200"))
    };
    ask().unwrap_or(false)
}

/// Why the server ended, from its error output: the end of it, and of a crash
/// its beginning, since Go writes every goroutine after the reason.
fn tail(path: &Path) -> String {
    let text = fs::read(path).map(|bytes| String::from_utf8_lossy(&bytes).trim().to_owned()).unwrap_or_default();
    if let Some(crash) = crash(&text) {
        return crash[..crash.floor_char_boundary(ERROR_TAIL)].to_owned();
    }
    let start = text.ceil_char_boundary(text.len().saturating_sub(ERROR_TAIL));
    text[start..].to_owned()
}

/// The output from the line on that begins Go's report of a crash.
fn crash(text: &str) -> Option<&str> {
    let begins = |line: &str| ["panic: ", "fatal error: ", "SIG"].iter().any(|prefix| line.starts_with(prefix));
    let line = text.lines().find(|line| begins(line))?;
    Some(&text[line.as_ptr() as usize - text.as_ptr() as usize..])
}

#[cfg(all(test, unix))]
mod tests {
    use super::*;
    use std::{os::unix::fs::PermissionsExt, sync::atomic::AtomicU32};

    static GO_ON: AtomicBool = AtomicBool::new(false);

    /// A directory of its own for one test, removed with it.
    struct Dir(PathBuf);

    impl Dir {
        fn new() -> Self {
            static NEXT: AtomicU32 = AtomicU32::new(0);
            let name = format!("server-process-{}-{}", std::process::id(), NEXT.fetch_add(1, Ordering::Relaxed));
            let path = std::env::temp_dir().join(name);
            fs::create_dir_all(&path).unwrap();
            Self(path)
        }

        /// A stand-in for `lumilio-server`: `init` and `run` are shell
        /// commands for `config init` and for the server itself. `cp` writes
        /// the program, so this process never holds it open: a child another
        /// test is forking would inherit the handle, and Linux refuses to run
        /// a file open for writing (ETXTBSY).
        fn config(&self, init: &str, run: &str) -> Config {
            let script = self.0.join("script");
            fs::write(&script, format!("#!/bin/sh\nif [ \"$1\" = config ]; then\n{init}\nexit\nfi\n{run}\n")).unwrap();
            let program = self.0.join("lumilio-server");
            assert!(Command::new("cp").arg(&script).arg(&program).status().unwrap().success());
            fs::set_permissions(&program, fs::Permissions::from_mode(0o755)).unwrap();
            Config {
                program,
                home: self.0.join("home"),
                storage: self.0.join("storage"),
                lan: false,
                lumen_nodes: vec![],
                external_mdns: false,
                tool_dirs: vec![],
                vips_home: None,
                hardware_accel: None,
            }
        }
    }

    impl Drop for Dir {
        fn drop(&mut self) {
            let _ = fs::remove_dir_all(&self.0);
        }
    }

    fn spawn(program: &Path) -> Server {
        let child = Command::new(program).stdin(Stdio::piped()).spawn().unwrap();
        Server { child, port: 0, token: Token::new().unwrap(), errors: program.with_file_name("errors") }
    }

    #[test]
    fn stop_closes_the_lifeline_and_waits() {
        let dir = Dir::new();
        let ended = dir.0.join("ended");
        let config = dir.config("", &format!("cat > /dev/null; touch '{}'", ended.display()));
        assert!(spawn(&config.program).stop());
        assert!(ended.exists(), "the program ran to its end");
    }

    #[test]
    fn an_early_exit_reports_the_error_output() {
        let dir = Dir::new();
        let config = dir.config("", "echo 'startup failure: catalog_locked' >&2; exit 1");
        match Server::start(&config, &GO_ON) {
            Err(Error::Exited { status, output }) => {
                assert_eq!(status.code(), Some(1));
                assert_eq!(output, "startup failure: catalog_locked");
            }
            Err(other) => panic!("{other}"),
            Ok(_) => panic!("started"),
        }
    }

    #[test]
    fn a_server_that_ends_by_itself_says_why() {
        let dir = Dir::new();
        fs::write(dir.0.join("errors"), "server exited with error: x\n").unwrap();
        let mut server = spawn(&dir.config("", "cat > /dev/null; exit 3").program);
        assert!(server.ended().unwrap().is_none());
        drop(server.child.stdin.take());
        server.child.wait().unwrap();
        let why = server.ended().unwrap().expect("it ended").to_string();
        assert!(why.ends_with("\nserver exited with error: x"), "{why}");
    }

    #[test]
    fn a_crash_is_told_from_its_reason_on() {
        let dir = Dir::new();
        let path = dir.0.join("errors");
        let goroutines = "goroutine 1 [running]:\nmain.main()\n".repeat(200);
        fs::write(&path, format!("a warning\nSIGSEGV: segmentation violation\nPC=0x1\n{goroutines}")).unwrap();
        let said = tail(&path);
        assert!(said.starts_with("SIGSEGV: segmentation violation\nPC=0x1\n") && said.len() <= ERROR_TAIL, "{said}");
    }

    #[test]
    fn the_error_output_of_the_server_before_is_kept() {
        let dir = Dir::new();
        for n in [1, 2] {
            let _ = Server::start(&dir.config("", &format!("echo {n} >&2; exit 1")), &GO_ON);
        }
        let logs = dir.0.join("home/state/logs");
        assert_eq!(fs::read_to_string(logs.join("stderr.previous.log")).unwrap(), "1\n");
        assert_eq!(fs::read_to_string(logs.join("stderr.log")).unwrap(), "2\n");
    }

    #[test]
    fn a_cancelled_start_stops_the_server() {
        let dir = Dir::new();
        let ended = dir.0.join("ended");
        let config = dir.config("", &format!("cat > /dev/null; touch '{}'", ended.display()));
        match Server::start(&config, &AtomicBool::new(true)) {
            Err(Error::Cancelled) => assert!(ended.exists()),
            Err(other) => panic!("{other}"),
            Ok(_) => panic!("started"),
        }
    }

    #[test]
    fn the_server_reads_its_token_first() {
        let dir = Dir::new();
        let read = dir.0.join("read");
        let mut config = dir.config("", &format!("echo \"$*\" > '{0}'; head -n 1 >> '{0}'; exit 1", read.display()));
        assert!(matches!(Server::start(&config, &GO_ON), Err(Error::Exited { .. })));
        config.external_mdns = true;
        let without = fs::read_to_string(&read).unwrap();
        assert!(matches!(Server::start(&config, &GO_ON), Err(Error::Exited { .. })));
        assert!(fs::read_to_string(&read).unwrap().contains(" --host-token-stdin --mdns=external\n"));
        let read = without;
        let (arguments, token) = read.trim_end().split_once('\n').unwrap();
        assert!(arguments.ends_with("--exit-on-stdin-close --host-token-stdin"), "{arguments}");
        assert_eq!(token.len(), 64);
        assert!(!arguments.contains(token));
    }

    #[test]
    fn a_refused_manifest_reports_the_reason() {
        let dir = Dir::new();
        let config = dir.config("echo 'too new' >&2; exit 2", "exit 0");
        match Server::start(&config, &GO_ON) {
            Err(Error::Manifest(message)) => assert_eq!(message, "too new"),
            Err(other) => panic!("{other}"),
            Ok(_) => panic!("started"),
        }
    }

    #[test]
    fn the_program_gets_the_tools_and_the_modules() {
        let dir = Dir::new();
        let mut config = dir.config("echo \"PATH=$PATH $VIPSHOME\" >&2; exit 2", "");
        config.tool_dirs = vec!["/tools".into()];
        config.vips_home = Some("/app/Resources".into());
        let error = Server::start(&config, &GO_ON).err().expect("refused").to_string();
        assert!(error.contains("/tools:") && error.ends_with(" /app/Resources"), "{error}");
    }

    #[test]
    fn the_manifest_gets_what_is_set() {
        let dir = Dir::new();
        let mut config = dir.config("echo \"$*\" >&2; exit 2", "");
        let asked = |config: &Config| write_manifest(config, 7000, Path::new("m")).unwrap_err().to_string();
        let plain = asked(&config);
        assert!(plain.contains(" --profile desktop-local --listen 127.0.0.1:7000 "), "{plain}");
        assert!(!plain.contains("--hardware-accel") && !plain.contains("--lumen-node"), "{plain}");
        config.lan = true;
        config.lumen_nodes = vec!["lumi:50051".into()];
        config.hardware_accel = Some("none");
        let full = asked(&config);
        assert!(full.contains(" --profile desktop-lan-http --listen 0.0.0.0:7000 "), "{full}");
        assert!(full.ends_with(" --lumen-node lumi:50051 --hardware-accel none"), "{full}");
    }

    #[test]
    fn a_missing_program_is_named() {
        let dir = Dir::new();
        let mut config = dir.config("", "");
        config.program = dir.0.join("absent");
        let error = Server::start(&config, &GO_ON).err().expect("no program").to_string();
        assert!(error.contains("absent"), "{error}");
    }

    #[test]
    fn a_taken_port_is_passed_over() {
        let listener = TcpListener::bind((Ipv4Addr::LOCALHOST, 0)).unwrap();
        let taken = listener.local_addr().unwrap().port();
        for address in [Ipv4Addr::LOCALHOST, Ipv4Addr::UNSPECIFIED] {
            assert!(!is_free(address, taken));
        }
        let port = free_port(Ipv4Addr::LOCALHOST, taken, 20, Duration::ZERO).expect("a free port after it");
        assert!(port > taken);
    }

    #[test]
    fn only_a_200_is_ready() {
        for (answer, ready) in [("HTTP/1.1 200 OK\r\n\r\n", true), ("HTTP/1.1 503 Service Unavailable\r\n\r\n", false), ("HTTP", false)] {
            let listener = TcpListener::bind((Ipv4Addr::LOCALHOST, 0)).unwrap();
            let port = listener.local_addr().unwrap().port();
            let server = std::thread::spawn(move || {
                let (mut stream, _) = listener.accept().unwrap();
                // All of the request, as a server reads it: closing with some
                // of it unread resets the connection under the answer.
                let mut request = Vec::new();
                let mut byte = [0; 1];
                while !request.ends_with(b"\r\n\r\n") {
                    stream.read_exact(&mut byte).unwrap();
                    request.push(byte[0]);
                }
                stream.write_all(answer.as_bytes()).unwrap();
            });
            assert_eq!(is_ready(port), ready, "{answer:?}");
            server.join().unwrap();
        }
    }
}

/// The other tests' stand-ins are shell scripts.
#[cfg(all(test, windows))]
mod tests {
    use super::*;

    #[test]
    fn stop_closes_the_lifeline_and_waits() {
        // It reads its standard input to the end, then ends.
        let sort = PathBuf::from(std::env::var_os("SystemRoot").unwrap()).join("System32\\sort.exe");
        let child = Command::new(sort).stdin(Stdio::piped()).stdout(Stdio::null()).spawn().unwrap();
        let mut server = Server { child, port: 0, token: Token::new().unwrap(), errors: PathBuf::new() };
        assert!(server.is_running());
        assert!(server.stop());
    }
}
