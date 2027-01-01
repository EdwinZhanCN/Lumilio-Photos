//! Signing in from the desktop apps: every request under `/api/v1/auth/` to
//! the one Server of this process, and its refresh cookie, which stays in here
//! and with the system: in the macOS keychain or the Windows Credential
//! Manager. On the web the browser does this.
use auth_session::{AuthSession, Error, Store};
use nsh_core::prelude::*;
use std::{
    collections::BTreeMap,
    sync::{Arc, Mutex, PoisonError},
};

#[native_module("lumilio-auth")]
fn native(registry: &mut Registry) {
    registry.module::<Auth>();
}

static SESSION: Mutex<Option<Arc<AuthSession>>> = Mutex::new(None);

fn session() -> Result<Arc<AuthSession>, String> {
    SESSION.lock().unwrap_or_else(PoisonError::into_inner).clone().ok_or_else(|| "no Server is chosen".into())
}

/// The sign-in with the Server of this process.
#[module]
pub struct Auth;

#[module]
impl Auth {
    /// Chooses the Server at `origin`; its sign-in is kept under `account`.
    pub fn open(origin: String, account: String) {
        let session = AuthSession::new(origin, account, store());
        *SESSION.lock().unwrap_or_else(PoisonError::into_inner) = Some(Arc::new(session));
    }

    /// Reads the sign-in from the system, which may ask the user first and wait
    /// for them; resolves with why it did not let the app, if it did not.
    pub async fn unlock() -> Result<Option<String>, String> {
        let session = session()?;
        match blocking(move || session.unlock()).await.map_err(text)? {
            Ok(()) => Ok(None),
            Err(Error::Store(why)) => Ok(Some(why)),
            Err(error) => Err(text(error)),
        }
    }

    /// Whether the system is reading or keeping the sign-in now, perhaps
    /// waiting for the user.
    pub fn storing() -> bool {
        session().is_ok_and(|session| session.storing())
    }

    /// Sends a request to `path`. It runs to its end, and what it signs in is
    /// kept, whether or not anyone still waits for the answer.
    pub async fn send(method: String, path: String, headers: BTreeMap<String, String>, body: Option<String>) -> Result<AuthAnswer, String> {
        let session = session()?;
        let headers: Vec<_> = headers.into_iter().collect();
        match blocking(move || session.send(&method, &path, &headers, body.as_deref())).await.map_err(text)? {
            Ok(answer) => Ok(AuthAnswer { status: answer.status.into(), headers: answer.headers.into_iter().collect(), body: answer.body, unkept: None }),
            Err(Error::Store(why)) => Ok(AuthAnswer { unkept: Some(why), ..Default::default() }),
            Err(error) => Err(text(error)),
        }
    }

    /// Forgets the sign-in on this computer.
    pub async fn forget() -> Result<(), String> {
        let session = session()?;
        blocking(move || session.forget()).await.map_err(text)?.map_err(text)
    }
}

/// What the Server answered.
#[derive(Clone, Debug, Default, PartialEq, JsObject)]
pub struct AuthAnswer {
    /// The HTTP status.
    pub status: u32,
    /// The headers, without cookies.
    pub headers: BTreeMap<String, String>,
    /// The body, as text.
    pub body: String,
    /// Why the system cannot read or keep the sign-in; there is no answer then.
    pub unkept: Option<String>,
}

/// What the sign-ins are kept under: the app's id, so an app packaged under
/// another one has its own.
#[cfg(any(target_os = "macos", windows))]
fn service() -> String {
    let id = nsh_core::data_dir().and_then(|dir| Some(dir.file_name()?.to_str()?.to_owned()));
    id.unwrap_or_else(|| "photos.lumilio.app".into())
}

#[cfg(target_os = "macos")]
fn store() -> Box<dyn Store> {
    Box::new(auth_session::Keychain { service: service() })
}

#[cfg(windows)]
fn store() -> Box<dyn Store> {
    Box::new(auth_session::Credentials { service: service() })
}

/// Only tests run the app on another system; there a sign-in lasts as long as
/// the app runs.
#[cfg(not(any(target_os = "macos", windows)))]
fn store() -> Box<dyn Store> {
    Box::new(auth_session::Memory::default())
}

fn text(error: impl std::fmt::Display) -> String {
    error.to_string()
}
