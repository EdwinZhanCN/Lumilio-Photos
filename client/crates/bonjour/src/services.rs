//! What a browse has learned so far, and what it comes to.
#![cfg_attr(not(target_os = "macos"), allow(dead_code))]
use super::Found;
use std::{
    collections::{BTreeMap, BTreeSet},
    ffi::CString,
    net::{Ipv4Addr, SocketAddrV4},
};

/// The TXT key under which an announcement says which process made it.
pub const OWN: &str = "id";
/// As many instances are followed at once, each over a connection of its own to
/// the responder, so a network cannot use up what this process may open.
const INSTANCES: usize = 64;
/// As many addresses of one instance are kept.
const ADDRESSES: usize = 8;

/// An instance as one network interface shows it: one computer on Wi-Fi and a
/// cable shows each of its services twice.
#[derive(Clone, Debug, PartialEq, Eq, PartialOrd, Ord)]
pub struct Instance {
    /// As it was announced, which may be no UTF-8: it is found by these bytes.
    pub name: CString,
    pub interface: u32,
}

/// Where an instance is, without its host's address.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Location {
    pub host: CString,
    pub port: u16,
    pub txt: BTreeMap<String, String>,
}

#[derive(Clone, Default)]
struct Known {
    location: Option<Location>,
    addresses: BTreeSet<Ipv4Addr>,
}

#[derive(Clone, Default)]
pub struct Services(BTreeMap<Instance, Known>);

impl Services {
    /// Whether it is new, and there is room for it.
    pub fn came(&mut self, instance: Instance) -> bool {
        let new = !self.0.contains_key(&instance) && self.0.len() < INSTANCES;
        if new {
            self.0.insert(instance, Known::default());
        }
        new
    }

    pub fn went(&mut self, instance: &Instance) {
        self.0.remove(instance);
    }

    pub fn located(&mut self, instance: &Instance, location: Location) {
        if let Some(known) = self.0.get_mut(instance) {
            known.location = Some(location);
        }
    }

    pub fn addressed(&mut self, instance: &Instance, address: Ipv4Addr, there: bool) {
        if let Some(known) = self.0.get_mut(instance) {
            if !there {
                known.addresses.remove(&address);
            } else if known.addresses.len() < ADDRESSES {
                known.addresses.insert(address);
            }
        }
    }

    /// Both, where `newer` knows better.
    #[cfg(any(windows, test))]
    pub fn joined(&self, newer: &Self) -> Self {
        let mut all = self.clone();
        for (instance, known) in &newer.0 {
            let to = all.0.entry(instance.clone()).or_default();
            to.location = known.location.clone().or(to.location.take());
            to.addresses.extend(&known.addresses);
        }
        all
    }

    /// Every service that can be reached, by name; those that say they are `own`
    /// are this process's.
    pub fn found(&self, own: &str) -> Vec<Found> {
        let mut found: Vec<Found> = Vec::new();
        for (instance, known) in &self.0 {
            // An interface without a DHCP server has a link-local address, too,
            // which few others reach.
            let Some(&address) = known.addresses.iter().min_by_key(|address| (address.is_link_local(), **address)) else { continue };
            let Some(location) = &known.location else { continue };
            let name = instance.name.to_string_lossy();
            if found.last().is_some_and(|last| last.name == name) {
                continue;
            }
            found.push(Found {
                name: name.into_owned(),
                address: SocketAddrV4::new(address, location.port),
                txt: location.txt.clone(),
                own: location.txt.get(OWN).is_some_and(|id| id == own),
            });
        }
        found
    }
}

/// Reads a TXT record: strings that each follow their length.
pub fn txt(mut record: &[u8]) -> BTreeMap<String, String> {
    let strings = std::iter::from_fn(|| {
        let [length, rest @ ..] = record else { return None };
        let (string, rest) = rest.split_at(rest.len().min(usize::from(*length)));
        record = rest;
        Some(String::from_utf8_lossy(string))
    });
    entries(strings)
}

/// The entries of a TXT record's strings, `key=value` or only a key. The first
/// of two with one key counts (RFC 6763, section 6.4).
pub fn entries(strings: impl IntoIterator<Item = impl AsRef<str>>) -> BTreeMap<String, String> {
    let mut entries = BTreeMap::new();
    for string in strings {
        let string = string.as_ref();
        let (key, value) = string.split_once('=').unwrap_or((string, ""));
        if !key.is_empty() {
            entries.entry(key.to_owned()).or_insert_with(|| value.to_owned());
        }
    }
    entries
}

#[cfg(test)]
mod tests {
    use super::*;

    fn instance(name: &str, interface: u32) -> Instance {
        Instance { name: CString::new(name).unwrap(), interface }
    }

    fn at(port: u16, id: &str) -> Location {
        Location { host: c"attic.local.".into(), port, txt: [(OWN.to_owned(), id.to_owned())].into() }
    }

    #[test]
    fn a_service_is_found_once_it_can_be_reached_and_only_once() {
        let mut services = Services::default();
        let (wifi, cable) = (instance("attic", 4), instance("attic", 7));
        assert!(services.came(wifi.clone()) && services.came(cable.clone()) && !services.came(wifi.clone()));
        services.located(&wifi, at(50051, "a"));
        assert_eq!(services.found("b"), []);
        services.addressed(&wifi, Ipv4Addr::new(169, 254, 1, 1), true);
        services.addressed(&wifi, Ipv4Addr::new(192, 168, 1, 9), true);
        services.located(&cable, at(50051, "a"));
        services.addressed(&cable, Ipv4Addr::new(192, 168, 1, 10), true);
        let found = services.found("b");
        assert_eq!(found.len(), 1);
        assert_eq!(found[0].address, "192.168.1.9:50051".parse().unwrap());
        // The one interface goes, the other still has it.
        services.went(&wifi);
        assert_eq!(services.found("a")[0].address, "192.168.1.10:50051".parse().unwrap());
        assert!(services.found("a")[0].own && !services.found("b")[0].own);
        services.addressed(&cable, Ipv4Addr::new(192, 168, 1, 10), false);
        assert_eq!(services.found("b"), []);
    }

    #[test]
    fn what_is_gone_is_not_brought_back() {
        let mut services = Services::default();
        services.located(&instance("attic", 4), at(1, "a"));
        services.addressed(&instance("attic", 4), Ipv4Addr::LOCALHOST, true);
        assert_eq!(services.found("b"), []);
    }

    #[test]
    fn a_crowded_network_is_followed_in_part() {
        let mut services = Services::default();
        let instances: Vec<_> = (0..INSTANCES).map(|at| instance("attic", at as u32)).collect();
        assert!(instances.iter().all(|instance| services.came(instance.clone())));
        assert!(!services.came(instance("study", 0)));
        services.went(&instances[0]);
        assert!(services.came(instance("study", 0)));
    }

    #[test]
    fn a_txt_record_is_read_entry_by_entry() {
        let entries = txt(b"\x08name=box\x04flag\x0bname=second\x05a=b=c\x00\x02=x\x09cut");
        assert_eq!(entries, [("a", "b=c"), ("cut", ""), ("flag", ""), ("name", "box")].map(|(key, value)| (key.into(), value.into())).into());
        assert!(txt(&[]).is_empty() && txt(&[0]).is_empty());
    }
}
