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

/// The user's Credential Manager: a generic credential for each account, with
/// `service` in its name. It stays on this computer, encrypted for the user,
/// and every program they run can read it.
#[cfg(windows)]
pub struct Credentials {
    pub service: String,
}

#[cfg(windows)]
impl Credentials {
    fn target(&self, account: &str) -> Vec<u16> {
        wide(&format!("{}:{account}", self.service))
    }
}

#[cfg(windows)]
impl Store for Credentials {
    fn read(&self, account: &str) -> Result<Option<String>, String> {
        let target = self.target(account);
        let mut found = std::ptr::null_mut();
        // SAFETY: the name ends in a zero. What Windows hands out is valid
        // until it is freed, and copied before.
        let bytes = unsafe {
            if windows::CredReadW(target.as_ptr(), windows::GENERIC, 0, &mut found) == 0 {
                return if_missing(None);
            }
            let (blob, size) = ((*found).blob, (*found).blob_size as usize);
            let bytes = if size == 0 { vec![] } else { std::slice::from_raw_parts(blob, size).to_vec() };
            windows::CredFree(found);
            bytes
        };
        String::from_utf8(bytes).map(Some).map_err(|error| error.to_string())
    }

    fn write(&self, account: &str, cookie: Option<&str>) -> Result<(), String> {
        let mut target = self.target(account);
        let Some(cookie) = cookie else {
            // SAFETY: the name ends in a zero.
            return if unsafe { windows::CredDeleteW(target.as_ptr(), windows::GENERIC, 0) } == 0 { if_missing(()) } else { Ok(()) };
        };
        let (mut blob, mut user) = (cookie.as_bytes().to_vec(), wide(account));
        let credential = windows::Credential {
            flags: 0,
            kind: windows::GENERIC,
            target: target.as_mut_ptr(),
            comment: std::ptr::null_mut(),
            last_written: [0; 2],
            blob_size: blob.len() as u32,
            blob: blob.as_mut_ptr(),
            persist: windows::PERSIST_LOCAL_MACHINE,
            attribute_count: 0,
            attributes: std::ptr::null_mut(),
            target_alias: std::ptr::null_mut(),
            user: user.as_mut_ptr(),
        };
        // SAFETY: everything the credential points at outlives the call, which
        // copies it.
        if unsafe { windows::CredWriteW(&credential, 0) } == 0 { Err(std::io::Error::last_os_error().to_string()) } else { Ok(()) }
    }
}

/// `none` when the call that just failed found no credential, or why it failed.
#[cfg(windows)]
fn if_missing<T>(none: T) -> Result<T, String> {
    let error = std::io::Error::last_os_error();
    if error.raw_os_error() == Some(windows::NOT_FOUND) { Ok(none) } else { Err(error.to_string()) }
}

#[cfg(windows)]
fn wide(text: &str) -> Vec<u16> {
    text.encode_utf16().chain([0]).collect()
}

/// From `wincred.h` and `winerror.h`.
#[cfg(windows)]
mod windows {
    pub const GENERIC: u32 = 1;
    /// For the user on this computer, at every sign-in to Windows.
    pub const PERSIST_LOCAL_MACHINE: u32 = 2;
    pub const NOT_FOUND: i32 = 1168;

    /// `CREDENTIALW`.
    #[repr(C)]
    pub struct Credential {
        pub flags: u32,
        pub kind: u32,
        pub target: *mut u16,
        pub comment: *mut u16,
        pub last_written: [u32; 2],
        pub blob_size: u32,
        pub blob: *mut u8,
        pub persist: u32,
        pub attribute_count: u32,
        pub attributes: *mut u8,
        pub target_alias: *mut u16,
        pub user: *mut u16,
    }

    #[link(name = "advapi32")]
    unsafe extern "system" {
        pub fn CredReadW(target: *const u16, kind: u32, flags: u32, found: *mut *mut Credential) -> i32;
        pub fn CredWriteW(credential: *const Credential, flags: u32) -> i32;
        pub fn CredDeleteW(target: *const u16, kind: u32, flags: u32) -> i32;
        pub fn CredFree(found: *mut Credential);
    }
}

#[cfg(all(test, windows))]
mod tests {
    use super::*;

    #[test]
    fn a_credential_is_replaced_and_taken_away() {
        let store = Credentials { service: format!("lumilio-test-{}", std::process::id()) };
        let (account, other) = ("http://192.168.1.2:6680", "http://photos.local:6680");
        assert_eq!(store.read(account), Ok(None));
        store.write(account, Some("first")).unwrap();
        // The longest cookie the Server sets is far below the 2560 bytes that
        // Windows takes.
        let second = "s".repeat(1000);
        store.write(account, Some(&second)).unwrap();
        let another = Credentials { service: store.service.clone() };
        let kept = (another.read(account), another.read(other));
        store.write(account, None).unwrap();
        assert_eq!(kept, (Ok(Some(second)), Ok(None)));
        assert_eq!(store.read(account), Ok(None));
        store.write(account, None).expect("nothing to take away");
    }
}
