//! Files a Server answers with, saved on this computer: the answer streams to
//! the disk ([`Download`]), to the [`Place`] the user chose. Only a buffer of a
//! file is in memory at a time. Every function blocks; a caller with a UI runs
//! them on a thread of its own.
use std::{
    fmt, fs,
    io::{self, Read, Write},
    net::IpAddr,
    panic::{AssertUnwindSafe, catch_unwind},
    path::{Path, PathBuf},
    sync::{
        Mutex, PoisonError,
        atomic::{AtomicBool, AtomicU64, Ordering},
        mpsc::{SyncSender, sync_channel},
    },
    thread,
    time::Duration,
};
use ureq::{
    Agent, Body,
    http::{Request as HttpRequest, Response, Uri, header::CONTENT_LENGTH},
    tls::{RootCerts, TlsConfig},
};

const CONNECT: Duration = Duration::from_secs(30);
/// How long the Server may send nothing: before an export it encodes the photo.
const SILENT: Duration = Duration::from_secs(600);
const BUFFER: usize = 256 * 1024;
/// Buffers read before the disk has taken them.
const AHEAD: usize = 4;

/// What asks the Server for a file: a POST of `body`, or a GET without one.
#[derive(Clone, Debug, Default)]
pub struct Request {
    pub url: String,
    pub headers: Vec<(String, String)>,
    pub body: Option<String>,
}

/// Where a file goes.
#[derive(Clone, Debug)]
pub enum Place {
    /// At this path, over a file that is there.
    File(PathBuf),
    /// In `folder` as `name`, or as one like `photo (2).jpg` when that is
    /// taken. `name` is the Server's, and never leads out of the folder.
    Folder { folder: PathBuf, name: String },
}

impl Place {
    /// The path, unless the name is taken.
    fn path(&self) -> PathBuf {
        match self {
            Self::File(path) => path.clone(),
            Self::Folder { folder, name } => folder.join(safe_name(name)),
        }
    }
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

/// What comes of a request, in this order.
enum Event {
    /// The Server answers, with this many bytes if it says.
    Answer(Option<u64>),
    Bytes(Vec<u8>),
    /// That was all, or why there is no more.
    End(Result<(), Error>),
}

/// A file being saved, which another thread can watch and end.
pub struct Download {
    agent: Agent,
    aborted: AtomicBool,
    /// Where `save` waits, so an abort can wake it.
    waiting: Mutex<Option<SyncSender<Event>>>,
    received: AtomicU64,
    total: AtomicU64,
    /// Whether a part of it is on the disk.
    writing: AtomicBool,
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
        Self { agent, aborted: false.into(), waiting: None.into(), received: 0.into(), total: 0.into(), writing: false.into() }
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
        self.aborted.store(true, Ordering::SeqCst);
        self.agent.clone().shutdown();
        if let Some(save) = self.waiting.lock().unwrap_or_else(PoisonError::into_inner).as_ref() {
            // Full, it is awake.
            let _ = save.try_send(Event::End(Err(Error::Aborted)));
        }
    }

    /// Whether it was aborted and no part of it is left on the disk.
    pub fn is_gone(&self) -> bool {
        self.aborted.load(Ordering::SeqCst) && !self.writing.load(Ordering::SeqCst)
    }

    /// Saves what the Server answers to `request` at `place`; the path it got.
    /// Until all of it has come it is beside that under another name, so no
    /// file of that name is ever a part; a download that fails leaves nothing.
    pub fn save(&self, request: &Request, place: &Place) -> Result<PathBuf, Error> {
        let saved = self.receive(request, place);
        self.writing.store(false, Ordering::SeqCst);
        // Nobody reads the rest of what the Server sends.
        self.agent.clone().shutdown();
        saved.map_err(|error| if self.is_aborted() { Error::Aborted } else { error })
    }

    fn is_aborted(&self) -> bool {
        self.aborted.load(Ordering::SeqCst)
    }

    fn receive(&self, request: &Request, place: &Place) -> Result<PathBuf, Error> {
        let (sender, events) = sync_channel(AHEAD);
        *self.waiting.lock().unwrap_or_else(PoisonError::into_inner) = Some(sender.clone());
        let next = || {
            let event = events.recv().expect("`waiting` can send");
            if self.is_aborted() { Err(Error::Aborted) } else { Ok(event) }
        };
        if self.is_aborted() {
            return Err(Error::Aborted);
        }
        // On a thread of its own, which an abort leaves behind: connecting
        // cannot be interrupted, and on Windows a read that waits for the Server
        // goes on for two minutes after its connection is shut down.
        thread::spawn({
            let (agent, request) = (self.agent.clone(), request.clone());
            move || {
                let end = catch_unwind(AssertUnwindSafe(|| fetch(&agent, &request, &sender)));
                let end = end.unwrap_or_else(|_| Err(Error::Failed("the request panicked".into())));
                let _ = sender.send(Event::End(end));
            }
        });
        match next()? {
            Event::Answer(length) => self.total.store(length.unwrap_or(0), Ordering::Relaxed),
            Event::End(Err(error)) => return Err(error),
            Event::Bytes(_) | Event::End(Ok(())) => unreachable!("the answer comes first"),
        }
        let path = place.path();
        self.writing.store(true, Ordering::SeqCst);
        // An abort that came before that holds here: nobody waits for the rest.
        if self.is_aborted() {
            return Err(Error::Aborted);
        }
        put(place, |file| {
            loop {
                match next()? {
                    Event::Bytes(bytes) => {
                        file.write_all(&bytes).map_err(at(&path))?;
                        self.received.fetch_add(bytes.len() as u64, Ordering::Relaxed);
                    }
                    Event::End(end) => return end,
                    Event::Answer(_) => unreachable!("there is one answer"),
                }
            }
        })
    }
}

/// Sends `request`, and to `save` what comes of it, until nobody listens there.
fn fetch(agent: &Agent, request: &Request, save: &SyncSender<Event>) -> Result<(), Error> {
    let failed = |error: &dyn fmt::Display| Error::Failed(error.to_string());
    let mut answer = send(agent, request).map_err(|error| failed(&error))?;
    if !answer.status().is_success() {
        return Err(Error::Refused(answer.status().as_u16()));
    }
    let length = answer.headers().get(CONTENT_LENGTH).and_then(|length| length.to_str().ok()?.parse().ok());
    let mut heard = save.send(Event::Answer(length)).is_ok();
    let mut body = answer.body_mut().as_reader();
    let mut buffer = vec![0; BUFFER];
    while heard {
        let read = body.read(&mut buffer).map_err(|error| failed(&error))?;
        if read == 0 {
            break;
        }
        heard = save.send(Event::Bytes(buffer[..read].to_vec())).is_ok();
    }
    Ok(())
}

fn send(agent: &Agent, request: &Request) -> Result<Response<Body>, ureq::Error> {
    let mut http = HttpRequest::builder().uri(&request.url);
    // A proxy from the environment cannot reach this computer.
    let direct = is_this_computer(&request.url);
    for (name, value) in &request.headers {
        http = http.header(name, value);
    }
    match &request.body {
        Some(body) => run(agent, http.method("POST").body(body)?, direct),
        None => run(agent, http.body(())?, direct),
    }
}

fn run(agent: &Agent, request: HttpRequest<impl ureq::AsSendBody>, direct: bool) -> Result<Response<Body>, ureq::Error> {
    if direct { agent.run(agent.configure_request(request).proxy(None).build()) } else { agent.run(request) }
}

fn is_this_computer(url: &str) -> bool {
    let host = url.parse::<Uri>().ok().and_then(|url| url.host().map(str::to_owned)).unwrap_or_default();
    host == "localhost" || host.trim_matches(['[', ']']).parse::<IpAddr>().is_ok_and(|ip| ip.is_loopback())
}

/// Writes `text` at `path`, over a file that is there.
pub fn write(path: &Path, text: &str) -> Result<(), Error> {
    put(&Place::File(path.to_owned()), |file| file.write_all(text.as_bytes()).map_err(at(path))).map(drop)
}

/// A new file beside the one it becomes; gone unless it did.
struct Part(PathBuf);

impl Drop for Part {
    fn drop(&mut self) {
        let _ = fs::remove_file(&self.0);
    }
}

/// Puts a file filled by `fill` at `place`; the path it got.
fn put(place: &Place, fill: impl FnOnce(&mut fs::File) -> Result<(), Error>) -> Result<PathBuf, Error> {
    use std::hash::{BuildHasher, RandomState};
    let path = place.path();
    // Seen in the folder, so a user whose computer went off can delete it.
    let part = path.with_file_name(format!("lumilio-{:016x}.part", RandomState::new().hash_one(0)));
    let mut file = fs::File::create_new(&part).map_err(at(&path))?;
    let part = Part(part);
    fill(&mut file)?;
    drop(file);
    let claimed = matches!(place, Place::Folder { .. });
    let path = if claimed { claim(&path).map_err(at(&path))? } else { path };
    if let Err(error) = fs::rename(&part.0, &path) {
        if claimed {
            let _ = fs::remove_file(&path);
        }
        return Err(at(&path)(error));
    }
    Ok(path)
}

/// Makes an empty file at `path`, or beside it under the next name that is
/// free, so that nothing else takes the name; its path.
fn claim(path: &Path) -> io::Result<PathBuf> {
    let name = path.file_name().unwrap_or_default().to_string_lossy();
    let (stem, extension) = match name.rfind('.') {
        None | Some(0) => (&*name, ""),
        Some(dot) => name.split_at(dot),
    };
    let others = (2..).map(|n| path.with_file_name(format!("{stem} ({n}){extension}")));
    for path in std::iter::once(path.to_owned()).chain(others) {
        match fs::File::create_new(&path) {
            Ok(_) => return Ok(path),
            Err(_) if fs::symlink_metadata(&path).is_ok() => {}
            Err(error) => return Err(error),
        }
    }
    unreachable!("there is always another name")
}

/// `name` as a file may be called on every desktop.
pub fn safe_name(name: &str) -> String {
    let name: String = name.chars().map(|c| if c.is_control() || r#"/\:*?"<>|"#.contains(c) { '_' } else { c }).collect();
    // Windows drops these from a name's end; `.` and `..` are no names.
    match name.trim_end_matches([' ', '.']) {
        "" => "download".into(),
        name => name.into(),
    }
}
