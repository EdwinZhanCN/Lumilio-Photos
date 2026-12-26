use std::{
    collections::BTreeMap,
    sync::{Mutex, PoisonError},
};

/// Where refresh cookies are kept between two starts, one per account.
pub trait Store: Send + Sync {
    fn read(&self, account: &str) -> Result<Option<String>, String>;
    /// Replaces the cookie at once, or takes it away with `None`.
    fn write(&self, account: &str, cookie: Option<&str>) -> Result<(), String>;
}

/// Keeps cookies as long as the process runs.
#[derive(Default)]
pub struct Memory(Mutex<BTreeMap<String, String>>);

impl Store for Memory {
    fn read(&self, account: &str) -> Result<Option<String>, String> {
        Ok(self.0.lock().unwrap_or_else(PoisonError::into_inner).get(account).cloned())
    }

    fn write(&self, account: &str, cookie: Option<&str>) -> Result<(), String> {
        let mut kept = self.0.lock().unwrap_or_else(PoisonError::into_inner);
        match cookie {
            Some(cookie) => kept.insert(account.into(), cookie.into()),
            None => kept.remove(account),
        };
        Ok(())
    }
}

/// The user's keychain: a password item of `service` for each account.
#[cfg(target_os = "macos")]
pub struct Keychain {
    pub service: String,
}

#[cfg(target_os = "macos")]
impl Store for Keychain {
    fn read(&self, account: &str) -> Result<Option<String>, String> {
        use security_framework::passwords::{PasswordOptions, generic_password};
        match generic_password(PasswordOptions::new_generic_password(&self.service, account)) {
            Ok(bytes) => String::from_utf8(bytes).map(Some).map_err(|error| error.to_string()),
            Err(error) if error.code() == NOT_FOUND => Ok(None),
            Err(error) => Err(error.to_string()),
        }
    }

    fn write(&self, account: &str, cookie: Option<&str>) -> Result<(), String> {
        use security_framework::passwords::{delete_generic_password, set_generic_password};
        let written = match cookie {
            Some(cookie) => set_generic_password(&self.service, account, cookie.as_bytes()),
            None => delete_generic_password(&self.service, account),
        };
        match written {
            Err(error) if cookie.is_some() || error.code() != NOT_FOUND => Err(error.to_string()),
            _ => Ok(()),
        }
    }
}

/// `errSecItemNotFound`.
#[cfg(target_os = "macos")]
const NOT_FOUND: i32 = -25300;
