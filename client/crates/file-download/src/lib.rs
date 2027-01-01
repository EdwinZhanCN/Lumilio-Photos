//! Files a Server answers with, saved on this computer: the answer streams to
//! the disk ([`Download`]), under a name of the user's or one that is free in
//! their folder ([`vacant`]). Only a buffer of a file is in memory at a time.
//! Every function blocks; a caller with a UI runs them on a thread of its own.
use std::{
    fmt, fs,
    io::{self, Read, Write},
    path::{Path, PathBuf},
    sync::atomic::{AtomicBool, AtomicU64, Ordering},
    time::Duration,
};
use ureq::{
    Agent, Body,
    http::{Request as HttpRequest, Response, header::CONTENT_LENGTH},
    tls::{RootCerts, TlsConfig},
};

const CONNECT: Duration = Duration::from_secs(30);
/// How long the Server may send nothing: before an export it encodes the photo.
const SILENT: Duration = Duration::from_secs(600);
const BUFFER: usize = 256 * 1024;

/// What asks the Server for a file: a POST of `body`, or a GET without one.
#[derive(Clone, Debug, Default)]
pub struct Request {
    pub url: String,
    pub headers: Vec<(String, String)>,
    pub body: Option<String>,
}

#[derive(Debug)]
pub enum Error {
    /// [`Download::abort`] ended it.
    Aborted,
    /// The Server refused, with this status.
    Refused(u16),
    /// The answer did not come, or not whole; why.
    Failed(String),
    /// The file could not be written.
    Disk { path: PathBuf, error: io::Error },
}

impl std::error::Error for Error {}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Aborted => f.write_str("aborted"),
            Self::Refused(status) => write!(f, "the Server answered {status}"),
            Self::Failed(why) => f.write_str(why),
            Self::Disk { path, error } => write!(f, "{}: {error}", path.display()),
        }
    }
}

fn at(path: &Path) -> impl FnOnce(io::Error) -> Error {
    let path = path.to_owned();
    move |error| Error::Disk { path, error }
}

/// A file being saved, which another thread can watch and end.
pub struct Download {
    agent: Agent,
    aborted: AtomicBool,
    received: AtomicU64,
    total: AtomicU64,
}

impl Default for Download {
    fn default() -> Self {
        let agent = Agent::config_builder()
            .http_status_as_error(false)
            .tls_config(TlsConfig::builder().root_certs(RootCerts::PlatformVerifier).build())
            .timeout_connect(Some(CONNECT))
            .timeout_per_read(Some(SILENT))
            .build()
            .into();
        Self { agent, aborted: false.into(), received: 0.into(), total: 0.into() }
    }
}

impl Download {
    /// The bytes saved, and how many there are: 0 while nobody knows, as of an
    /// archive the Server makes while it sends it.
    pub fn progress(&self) -> (u64, u64) {
        (self.received.load(Ordering::Relaxed), self.total.load(Ordering::Relaxed))
    }

    /// Ends the download, or keeps it from starting.
    pub fn abort(&self) {
        self.aborted.store(true, Ordering::Relaxed);
        self.agent.clone().shutdown();
    }

    pub fn is_aborted(&self) -> bool {
        self.aborted.load(Ordering::Relaxed)
    }

    /// Saves what the Server answers to `request` at `path`, over a file that
    /// is there. Until all of it has come it is beside `path` under another
    /// name, so `path` never holds a part; a download that fails leaves
    /// nothing.
    pub fn save(&self, request: &Request, path: &Path) -> Result<(), Error> {
        self.receive(request, path).map_err(|error| if self.is_aborted() { Error::Aborted } else { error })
    }

    fn receive(&self, request: &Request, path: &Path) -> Result<(), Error> {
        if self.is_aborted() {
            return Err(Error::Aborted);
        }
        let mut answer = self.send(request).map_err(|error| Error::Failed(error.to_string()))?;
        if !answer.status().is_success() {
            return Err(Error::Refused(answer.status().as_u16()));
        }
        let length = answer.headers().get(CONTENT_LENGTH).and_then(|length| length.to_str().ok()?.parse().ok());
        self.total.store(length.unwrap_or(0), Ordering::Relaxed);
        let mut body = answer.body_mut().as_reader();
        let mut buffer = vec![0; BUFFER];
        replace(path, |file| {
            loop {
                let read = body.read(&mut buffer).map_err(|error| Error::Failed(error.to_string()))?;
                if self.is_aborted() {
                    return Err(Error::Aborted);
                }
                if read == 0 {
                    return Ok(());
                }
                file.write_all(&buffer[..read]).map_err(at(path))?;
                self.received.fetch_add(read as u64, Ordering::Relaxed);
            }
        })
    }

    fn send(&self, request: &Request) -> Result<Response<Body>, ureq::Error> {
        let mut http = HttpRequest::builder().uri(&request.url);
        for (name, value) in &request.headers {
            http = http.header(name, value);
        }
        match &request.body {
            Some(body) => self.agent.run(http.method("POST").body(body)?),
            None => self.agent.run(http.body(())?),
        }
    }
}

/// Writes `text` at `path`, over a file that is there.
pub fn write(path: &Path, text: &str) -> Result<(), Error> {
    replace(path, |file| file.write_all(text.as_bytes()).map_err(at(path)))
}

/// A new file beside the one it becomes; gone unless it did.
struct Part(PathBuf);

impl Drop for Part {
    fn drop(&mut self) {
        let _ = fs::remove_file(&self.0);
    }
}

fn replace(path: &Path, fill: impl FnOnce(&mut fs::File) -> Result<(), Error>) -> Result<(), Error> {
    use std::hash::{BuildHasher, RandomState};
    // Seen in the folder, so a user whose computer went off can delete it.
    let name = format!("lumilio-{:016x}.part", RandomState::new().hash_one(0));
    let path_of_part = path.with_file_name(name);
    let mut file = fs::File::create_new(&path_of_part).map_err(at(path))?;
    let part = Part(path_of_part);
    fill(&mut file)?;
    drop(file);
    fs::rename(&part.0, path).map_err(at(path))
}

/// Where a file the Server calls `name` goes in `folder`: under that name, or
/// one like `photo (2).jpg` when it is taken. The name never leads out of the
/// folder.
pub fn vacant(folder: &Path, name: &str) -> PathBuf {
    let name: String = name.chars().map(|c| if c.is_control() || r#"/\:*?"<>|"#.contains(c) { '_' } else { c }).collect();
    // Windows drops these from a name's end; `.` and `..` are no names.
    let name = match name.trim_end_matches([' ', '.']) {
        "" => "download",
        name => name,
    };
    let free = |name: &str| Some(folder.join(name)).filter(|path| fs::symlink_metadata(path).is_err());
    let (stem, extension) = match name.rfind('.') {
        None | Some(0) => (name, ""),
        Some(dot) => name.split_at(dot),
    };
    free(name).unwrap_or_else(|| (2..).find_map(|n| free(&format!("{stem} ({n}){extension}"))).expect("a folder has room for another name"))
}
