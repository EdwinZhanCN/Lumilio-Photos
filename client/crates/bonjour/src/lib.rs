//! Finding services on the local network and announcing one, with the system's
//! own mDNS: Bonjour's `dns_sd` on macOS, the DNS client's `dnsapi` on Windows.
//! Elsewhere nothing is found and nothing announced ([`AVAILABLE`]).
//!
//! Each [`Browser`] and [`Announcement`] has a thread of its own, which waits
//! for the system and for its end.
#[cfg(target_os = "macos")]
#[path = "dns_sd.rs"]
mod system;

#[cfg(windows)]
#[path = "dnsapi.rs"]
mod system;

#[cfg(not(any(target_os = "macos", windows)))]
#[path = "nothing.rs"]
mod system;

#[cfg(any(windows, test))]
mod rounds;
mod services;

use std::{
    collections::{BTreeMap, hash_map::RandomState},
    hash::BuildHasher,
    net::SocketAddrV4,
    sync::LazyLock,
};

/// What this process's announcements are known by.
#[cfg_attr(not(any(target_os = "macos", windows)), allow(dead_code))]
static ID: LazyLock<String> = LazyLock::new(|| format!("{:016x}", RandomState::new().hash_one(0)));

/// Whether this system's mDNS is used here.
pub const AVAILABLE: bool = system::AVAILABLE;

/// A service of the type that was looked for.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Found {
    /// What it calls itself. No two have the same.
    pub name: String,
    pub address: SocketAddrV4,
    /// What it says of itself.
    pub txt: BTreeMap<String, String>,
    /// This process announces it.
    pub own: bool,
}

/// Looks for services until it is dropped.
pub struct Browser {
    _running: system::Running,
}

impl Browser {
    /// Looks for services of a type such as `_http._tcp`. `heard` gets all of
    /// them, by name, whenever one comes, goes or changes.
    pub fn new(service: &'static str, heard: impl FnMut(Vec<Found>) + Send + 'static) -> Self {
        Self { _running: system::browse(service, Box::new(heard)) }
    }
}

/// Announces a service until it is dropped.
pub struct Announcement {
    _running: system::Running,
}

impl Announcement {
    /// Announces a service of this computer on `port`, under the computer's name.
    pub fn new(service: &'static str, port: u16) -> Self {
        Self { _running: system::announce(service, port) }
    }
}

#[cfg(all(test, any(target_os = "macos", windows)))]
mod tests {
    use super::*;
    use std::{sync::mpsc, time::Duration};

    /// With the system's own responder: an announcement is found, as this
    /// process's, and is gone with its [`Announcement`].
    #[test]
    fn what_is_announced_is_found_until_it_ends() {
        const SERVICE: &str = "_lumilio-test._tcp";
        const PATIENCE: Duration = Duration::from_secs(60);
        let (heard, hear) = mpsc::channel();
        let _browser = Browser::new(SERVICE, move |found| drop(heard.send(found)));
        let announcement = Announcement::new(SERVICE, 6680);
        // Another computer in the network may run this test, too.
        let own = || hear.recv_timeout(PATIENCE).expect("nothing more was heard").into_iter().find(|found| found.own);
        let port = loop {
            if let Some(found) = own() {
                break found.address.port();
            }
        };
        assert_eq!(port, 6680);
        drop(announcement);
        while own().is_some() {}
    }

    /// Two of one name are told apart, and each goes by itself.
    #[test]
    fn a_name_that_is_taken_is_changed() {
        const SERVICE: &str = "_lumilio-twin._tcp";
        let (heard, hear) = mpsc::channel();
        let _browser = Browser::new(SERVICE, move |found| drop(heard.send(found)));
        let until = |ports: &[u16]| {
            while {
                let found = hear.recv_timeout(Duration::from_secs(60)).expect("nothing more was heard");
                let mut own: Vec<_> = found.iter().filter(|found| found.own).map(|found| found.address.port()).collect();
                own.sort_unstable();
                own != ports
            } {}
        };
        let _first = Announcement::new(SERVICE, 6680);
        until(&[6680]);
        let second = Announcement::new(SERVICE, 6681);
        until(&[6680, 6681]);
        drop(second);
        until(&[6680]);
    }
}
