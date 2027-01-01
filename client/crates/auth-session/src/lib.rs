//! A native app's sign-in with one Server: the requests under
//! `/api/v1/auth/`, and the refresh cookie they set and carry. The cookie
//! stays in here and in a [`Store`]; a caller never sees it. Every function
//! blocks; a caller with a UI runs them on a thread of its own.
mod store;

#[cfg(target_os = "macos")]
pub use store::Keychain;
#[cfg(windows)]
pub use store::Credentials;
pub use store::{Memory, Store};

use std::{
    fmt,
    net::IpAddr,
    sync::{
        Mutex, PoisonError,
        atomic::{AtomicBool, Ordering},
    },
    time::Duration,
};
use ureq::{
    Agent, Body,
    http::{Request, Response, Uri, header},
    tls::{RootCerts, TlsConfig},
};

/// The only paths the Server sends the cookie to, and reads it on.
const PATH: &str = "/api/v1/auth/";
const COOKIE: &str = "lumilio_refresh";
/// The requests that end the sign-in.
const SIGN_OUT: [&str; 2] = ["/api/v1/auth/csrf", "/api/v1/auth/logout"];
/// How long a request may take. The app gives up sooner, but one that
/// replaces the cookie must end here all the same.
const TIMEOUT: Duration = Duration::from_secs(30);

/// What the Server answered, whatever its status, without its cookies.
#[derive(Clone, Debug, PartialEq)]
pub struct Answer {
    pub status: u16,
    pub headers: Vec<(String, String)>,
    pub body: String,
}

#[derive(Debug)]
pub enum Error {
    /// A path the cookie does not belong to.
    Path(String),
    /// There is no answer; why.
    Failed(String),
    /// The cookie cannot be read or kept; why.
    Store(String),
}

impl std::error::Error for Error {}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Path(path) => write!(f, "{path}: not under {PATH}"),
            Self::Failed(why) => f.write_str(why),
            Self::Store(why) => write!(f, "the sign-in cannot be kept: {why}"),
        }
    }
}

/// The cookie as this process knows it.
enum Cookie {
    /// Only the store knows.
    Unread,
    /// As in the store.
    Kept(Option<String>),
    /// The store could not take it and has an older one.
    Unkept(Option<String>),
}

impl Cookie {
    fn known(&self) -> Option<String> {
        match self {
            Self::Unread => None,
            Self::Kept(value) | Self::Unkept(value) => value.clone(),
        }
    }
}

/// The sign-in with the Server at one origin.
pub struct AuthSession {
    origin: String,
    account: String,
    store: Box<dyn Store>,
    agent: Agent,
    /// Held for a whole request: each may replace the cookie, and the Server
    /// takes one shown after its replacement for a stolen one and signs the
    /// user out everywhere.
    cookie: Mutex<Cookie>,
    /// Whether the store is at work, which may be the user's to end.
    storing: AtomicBool,
}

impl AuthSession {
    /// The Server at `origin`, whose cookie `store` keeps under `account`.
    pub fn new(origin: impl Into<String>, account: impl Into<String>, store: Box<dyn Store>) -> Self {
        let origin = origin.into();
        let mut agent = Agent::config_builder();
        // A proxy from the environment cannot reach this computer.
        if is_this_computer(&origin) {
            agent = agent.proxy(None);
        }
        let agent = agent
            .http_status_as_error(false)
            // The cookie goes to this origin only: a redirect is the answer.
            .max_redirects(0)
            .max_redirects_will_error(false)
            .tls_config(TlsConfig::builder().root_certs(RootCerts::PlatformVerifier).build())
            .timeout_global(Some(TIMEOUT))
            .build()
            .into();
        Self { origin, account: account.into(), store, agent, cookie: Mutex::new(Cookie::Unread), storing: AtomicBool::new(false) }
    }

    /// Reads the cookie from the store, unless it is known, and writes it back.
    /// The system may ask the user before either, for as long as they take, so
    /// a caller does this before any request it bounds. A store that will not
    /// take the cookie says so here, while the Server has not replaced it yet.
    pub fn unlock(&self) -> Result<(), Error> {
        let mut cookie = self.cookie.lock().unwrap_or_else(PoisonError::into_inner);
        if let Cookie::Unread = *cookie
            && let Some(value) = self.current(&mut cookie)?
        {
            return self.keep(&mut cookie, Some(value));
        }
        self.current(&mut cookie).map(drop)
    }

    /// Whether the store is reading or keeping the cookie now. It may wait for
    /// the user, so this time is no fault of the Server's.
    pub fn storing(&self) -> bool {
        self.storing.load(Ordering::Relaxed)
    }

    /// Sends a request to `path`, under [`PATH`], and waits for the answer. A
    /// cookie the Server sets is in the store before this returns; when it
    /// cannot be, this fails, and the next request tries again.
    pub fn send(&self, method: &str, path: &str, headers: &[(String, String)], body: Option<&str>) -> Result<Answer, Error> {
        if !path.starts_with(PATH) || path.contains("..") {
            return Err(Error::Path(path.into()));
        }
        let mut cookie = self.cookie.lock().unwrap_or_else(PoisonError::into_inner);
        let current = match self.current(&mut cookie) {
            // Signing out takes the cookie away, kept or not.
            Err(Error::Store(_)) if SIGN_OUT.contains(&path) => cookie.known(),
            current => current?,
        };
        let mut request = Request::builder().method(method).uri(format!("{}{path}", self.origin));
        for (name, value) in headers.iter().filter(|(name, _)| !name.eq_ignore_ascii_case("cookie")) {
            request = request.header(name, value);
        }
        if let Some(value) = current {
            request = request.header(header::COOKIE, format!("{COOKIE}={value}"));
        }
        let failed = |error: ureq::Error| Error::Failed(error.to_string());
        let invalid = |error: ureq::http::Error| Error::Failed(error.to_string());
        let mut response = match body {
            Some(body) => self.agent.run(request.body(body).map_err(invalid)?),
            None => self.agent.run(request.body(()).map_err(invalid)?),
        }
        .map_err(failed)?;
        // Before the body: the Server has replaced the cookie whether or not
        // the rest arrives.
        if let Some(set) = set_cookie(&response)
            && let Err(error) = self.keep(&mut cookie, set)
        {
            // Better none at the next start than the replaced one.
            let _ = self.stored(|store| store.write(&self.account, None));
            return Err(error);
        }
        drop(cookie);
        let headers = response
            .headers()
            .iter()
            .filter(|(name, _)| *name != header::SET_COOKIE)
            .filter_map(|(name, value)| Some((name.to_string(), value.to_str().ok()?.to_owned())))
            .collect();
        Ok(Answer { status: response.status().as_u16(), headers, body: response.body_mut().read_to_string().map_err(failed)? })
    }

    /// Forgets the sign-in on this computer, whatever the Server knows.
    pub fn forget(&self) -> Result<(), Error> {
        self.keep(&mut self.cookie.lock().unwrap_or_else(PoisonError::into_inner), None)
    }

    fn current(&self, cookie: &mut Cookie) -> Result<Option<String>, Error> {
        match cookie {
            Cookie::Kept(value) => Ok(value.clone()),
            Cookie::Unread => {
                let value = self.stored(|store| store.read(&self.account))?;
                *cookie = Cookie::Kept(value.clone());
                Ok(value)
            }
            Cookie::Unkept(value) => {
                let value = value.clone();
                self.keep(cookie, value.clone())?;
                Ok(value)
            }
        }
    }

    fn keep(&self, cookie: &mut Cookie, value: Option<String>) -> Result<(), Error> {
        let kept = self.stored(|store| store.write(&self.account, value.as_deref()));
        *cookie = if kept.is_ok() { Cookie::Kept(value) } else { Cookie::Unkept(value) };
        kept
    }

    fn stored<T>(&self, work: impl FnOnce(&dyn Store) -> Result<T, String>) -> Result<T, Error> {
        self.storing.store(true, Ordering::Relaxed);
        let done = work(&*self.store);
        self.storing.store(false, Ordering::Relaxed);
        done.map_err(Error::Store)
    }
}

fn is_this_computer(origin: &str) -> bool {
    let host = origin.parse::<Uri>().ok().and_then(|uri| uri.host().map(str::to_owned)).unwrap_or_default();
    host == "localhost" || host.trim_matches(['[', ']']).parse::<IpAddr>().is_ok_and(|ip| ip.is_loopback())
}

/// The refresh cookie an answer sets: `Some(None)` when it takes it away.
fn set_cookie(response: &Response<Body>) -> Option<Option<String>> {
    let mut set = response.headers().get_all(header::SET_COOKIE).iter().filter_map(|value| {
        let (name, rest) = value.to_str().ok()?.split_once('=')?;
        (name.trim() == COOKIE).then(|| rest.split(';').next().unwrap_or_default().trim().to_owned())
    });
    set.next_back().map(|value| (!value.is_empty()).then_some(value))
}
