use crate::{
    Version,
    files::{at, unchanged},
};
use std::{
    fmt, fs,
    io::{self, Read, Seek, SeekFrom},
    mem,
    net::IpAddr,
    panic::{AssertUnwindSafe, catch_unwind},
    path::PathBuf,
    sync::{
        Arc, Mutex, MutexGuard, PoisonError,
        atomic::{AtomicU64, Ordering},
        mpsc::{Sender, channel},
    },
    thread,
    time::Duration,
    vec,
};
use ureq::{
    Agent, SendBody,
    http::Uri,
    tls::{RootCerts, TlsConfig},
};

const CONNECT: Duration = Duration::from_secs(30);
/// How long the Server may take nothing of what is being sent.
const STALLED: Duration = Duration::from_secs(60);
/// How long the Server may take to answer once it has everything: the last
/// chunk of a large file has it put the file together first.
const ANSWER: Duration = Duration::from_secs(600);
/// Kept for the next upload, each with its open connection.
const IDLE_AGENTS: usize = 4;

/// A file, or a byte range of one, as a field of a form.
#[derive(Clone, Debug)]
pub struct Part {
    /// The form field.
    pub name: String,
    pub path: PathBuf,
    /// What the form calls the file.
    pub filename: String,
    /// The bytes sent; the whole file without.
    pub range: Option<(u64, u64)>,
    /// The contents meant: the upload fails when the file has others.
    pub version: Version,
}

/// A multipart form: text fields, then files.
#[derive(Clone, Debug, Default)]
pub struct Form {
    pub url: String,
    pub headers: Vec<(String, String)>,
    pub fields: Vec<(String, String)>,
    pub parts: Vec<Part>,
}

/// What the Server answered, whatever its status.
#[derive(Clone, Debug, PartialEq)]
pub struct Answer {
    pub status: u16,
    pub body: String,
}

#[derive(Debug)]
pub enum Error {
    /// [`Upload::abort`] ended it.
    Aborted,
    /// There is no answer; why.
    Failed(String),
}

impl std::error::Error for Error {}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Aborted => f.write_str("aborted"),
            Self::Failed(why) => f.write_str(why),
        }
    }
}

/// One request at a time uses an agent, so that shutting the agent down ends
/// that request alone. Between requests they wait here with their connections.
static IDLE: Mutex<Vec<Agent>> = Mutex::new(vec![]);

fn lock<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    mutex.lock().unwrap_or_else(PoisonError::into_inner)
}

fn agent() -> Agent {
    let idle = lock(&IDLE).pop();
    idle.unwrap_or_else(|| {
        Agent::config_builder()
            .http_status_as_error(false)
            // A form read from the disk is sent once: a redirect is the answer.
            .max_redirects(0)
            .max_redirects_will_error(false)
            .tls_config(TlsConfig::builder().root_certs(RootCerts::PlatformVerifier).build())
            .timeout_connect(Some(CONNECT))
            .timeout_per_write(Some(STALLED))
            .timeout_recv_response(Some(ANSWER))
            .build()
            .into()
    })
}

#[derive(Default)]
enum State {
    #[default]
    Idle,
    Sending(Agent, Sender<Result<Answer, Error>>),
    Aborted,
}

/// A form being sent, which another thread can watch and end.
#[derive(Default)]
pub struct Upload {
    state: Mutex<State>,
    sent: Arc<AtomicU64>,
    total: AtomicU64,
}

impl Upload {
    /// The bytes sent, and those there are to send (0 before it starts).
    pub fn progress(&self) -> (u64, u64) {
        (self.sent.load(Ordering::Relaxed), self.total.load(Ordering::Relaxed))
    }

    /// Ends the request, at once when it is under way. One that starts later
    /// fails.
    pub fn abort(&self) {
        // Outside the lock: the sending thread takes it when it is woken.
        let was = mem::replace(&mut *lock(&self.state), State::Aborted);
        if let State::Sending(agent, answer) = was {
            agent.shutdown();
            let _ = answer.send(Err(Error::Aborted));
        }
    }

    pub fn is_aborted(&self) -> bool {
        matches!(*lock(&self.state), State::Aborted)
    }

    /// Posts `form` and waits for the answer.
    pub fn send(&self, form: Form) -> Result<Answer, Error> {
        let agent = agent();
        let (answered, answer) = channel();
        {
            let mut state = lock(&self.state);
            if matches!(*state, State::Aborted) {
                return Err(Error::Aborted);
            }
            *state = State::Sending(agent.clone(), answered.clone());
        }
        let boundary = boundary();
        let (body, length) = Body::new(form.fields, form.parts, &boundary, self.sent.clone());
        self.sent.store(0, Ordering::Relaxed);
        self.total.store(length, Ordering::Relaxed);
        // On a thread of its own, which an abort leaves behind: on Windows a
        // read that waits for the Server goes on for two minutes after its
        // connection is shut down.
        thread::spawn({
            let agent = agent.clone();
            move || {
                let post = || post(&agent, &form.url, form.headers, body, length, &boundary);
                let answer = catch_unwind(AssertUnwindSafe(post)).unwrap_or_else(|_| Err(Error::Failed("the request panicked".into())));
                answered.send(answer)
            }
        });
        let answer = answer.recv().expect("the state can answer");
        {
            let mut state = lock(&self.state);
            if matches!(*state, State::Aborted) {
                return Err(Error::Aborted);
            }
            *state = State::Idle;
        }
        // One whose connection failed goes.
        if answer.is_ok() {
            let mut idle = lock(&IDLE);
            if idle.len() < IDLE_AGENTS {
                idle.push(agent);
            }
        }
        answer
    }
}

fn post(agent: &Agent, url: &str, headers: Vec<(String, String)>, mut body: Body, length: u64, boundary: &str) -> Result<Answer, Error> {
    let mut request = agent.post(url).header("Content-Type", format!("multipart/form-data; boundary={boundary}")).header("Content-Length", length.to_string());
    for (name, value) in headers {
        request = request.header(name, value);
    }
    // A proxy from the environment cannot reach this computer.
    if is_this_computer(url) {
        request = request.config().proxy(None).build();
    }
    let failed = |error: ureq::Error| Error::Failed(error.to_string());
    let mut response = request.send(SendBody::from_reader(&mut body)).map_err(failed)?;
    let status = response.status().as_u16();
    Ok(Answer { status, body: response.body_mut().read_to_string().map_err(failed)? })
}

fn is_this_computer(url: &str) -> bool {
    let host = url.parse::<Uri>().ok().and_then(|url| url.host().map(str::to_owned)).unwrap_or_default();
    host == "localhost" || host.trim_matches(['[', ']']).parse::<IpAddr>().is_ok_and(|ip| ip.is_loopback())
}

/// Unlike anything in the files: 128 random bits, which the standard library
/// has as the keys of its hash maps.
fn boundary() -> String {
    use std::hash::{BuildHasher, RandomState};
    format!("lumilio-{:016x}{:016x}", RandomState::new().hash_one(0), RandomState::new().hash_one(1))
}

/// A field or file name in a part's header, escaped as browsers do.
fn quoted(name: &str) -> String {
    name.replace('"', "%22").replace('\r', "%0D").replace('\n', "%0A")
}

enum Piece {
    Text(io::Cursor<Vec<u8>>),
    File(Part),
    Open { file: io::Take<fs::File>, part: Part },
}

/// The form as it goes over the wire, a file opened when its turn comes.
struct Body {
    pieces: vec::IntoIter<Piece>,
    now: Option<Piece>,
    sent: Arc<AtomicU64>,
}

impl Body {
    fn new(fields: Vec<(String, String)>, parts: Vec<Part>, boundary: &str, sent: Arc<AtomicU64>) -> (Self, u64) {
        let mut length = 0;
        let mut pieces = vec![];
        let mut text = |pieces: &mut Vec<Piece>, text: String| {
            length += text.len() as u64;
            pieces.push(Piece::Text(io::Cursor::new(text.into_bytes())));
        };
        for (name, value) in fields {
            text(&mut pieces, format!("--{boundary}\r\nContent-Disposition: form-data; name=\"{}\"\r\n\r\n{value}\r\n", quoted(&name)));
        }
        let mut files = 0;
        for part in parts {
            let header = format!("name=\"{}\"; filename=\"{}\"", quoted(&part.name), quoted(&part.filename));
            text(&mut pieces, format!("--{boundary}\r\nContent-Disposition: form-data; {header}\r\nContent-Type: application/octet-stream\r\n\r\n"));
            let (start, end) = part.range.unwrap_or((0, part.version.size));
            files += end.saturating_sub(start);
            pieces.push(Piece::File(part));
            text(&mut pieces, "\r\n".into());
        }
        text(&mut pieces, format!("--{boundary}--\r\n"));
        (Self { pieces: pieces.into_iter(), now: None, sent }, length + files)
    }
}

impl Read for Body {
    fn read(&mut self, buffer: &mut [u8]) -> io::Result<usize> {
        if buffer.is_empty() {
            return Ok(0);
        }
        loop {
            let read = match &mut self.now {
                Some(Piece::Text(text)) => text.read(buffer)?,
                Some(Piece::Open { file, part }) => {
                    let read = file.read(buffer).map_err(|error| io::Error::other(at(&part.path)(error)))?;
                    if read == 0 {
                        // The Server has a range of the version meant, whole.
                        unchanged(file.get_ref(), part.version).map_err(|error| io::Error::other(at(&part.path)(error)))?;
                    }
                    read
                }
                Some(Piece::File(_)) | None => 0,
            };
            if read > 0 {
                self.sent.fetch_add(read as u64, Ordering::Relaxed);
                return Ok(read);
            }
            self.now = match self.pieces.next() {
                None => return Ok(0),
                Some(Piece::File(part)) => Some(open(part)?),
                text => text,
            };
        }
    }
}

fn open(part: Part) -> io::Result<Piece> {
    let (start, end) = part.range.unwrap_or((0, part.version.size));
    let opened = fs::File::open(&part.path).and_then(|mut file| {
        unchanged(&file, part.version)?;
        file.seek(SeekFrom::Start(start))?;
        Ok(file.take(end.saturating_sub(start)))
    });
    match opened {
        Ok(file) => Ok(Piece::Open { file, part }),
        Err(error) => Err(io::Error::other(at(&part.path)(error))),
    }
}
