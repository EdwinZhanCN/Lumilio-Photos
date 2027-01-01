//! The Lumilio Servers in the local network, for the page where the user picks
//! one. Found with the system's own mDNS (crates/bonjour).
use bonjour::{Browser, Found};
use nsh_core::prelude::*;
use std::{
    collections::BTreeMap,
    sync::{Arc, Condvar, Mutex, MutexGuard, PoisonError},
    time::Duration,
};

#[native_module("lumilio-mdns")]
fn native(registry: &mut Registry) {
    registry.module::<Nearby>();
}

/// What a Server announces: server/internal/app/wire_mdns.go.
const LUMILIO: &str = "_lumilio._tcp";
/// How long a question whose answer has not changed is held.
const HOLD: Duration = Duration::from_secs(20);
/// As much of a name is shown; a computer's is no longer.
const NAME: usize = 63;

/// A Server that announces itself. Nothing says yet that it is one.
#[derive(Clone, Debug, PartialEq, JsObject)]
pub struct NearbyServer {
    /// What it calls itself.
    pub name: String,
    /// `host:port`.
    pub address: String,
}

/// The Servers found.
#[derive(Clone, Debug, PartialEq, JsObject)]
pub struct NearbyServers {
    /// Changes whenever they do.
    pub version: f64,
    /// By name.
    pub servers: Vec<NearbyServer>,
}

/// What a search has heard.
#[derive(Default)]
struct Heard {
    now: Mutex<Now>,
    changed: Condvar,
}

#[derive(Default)]
struct Now {
    version: u32,
    servers: Vec<NearbyServer>,
    ended: bool,
}

/// The searches that go on, by what the app calls them.
static SEARCHES: Mutex<BTreeMap<u32, (Browser, Arc<Heard>)>> = Mutex::new(BTreeMap::new());

fn locked<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    mutex.lock().unwrap_or_else(PoisonError::into_inner)
}

/// The Servers in the local network.
#[module]
pub struct Nearby;

#[module]
impl Nearby {
    /// Starts a search; resolves with what the other calls name it by. None
    /// where this system is not searched.
    pub async fn start() -> Result<Option<u32>, String> {
        if !bonjour::AVAILABLE {
            return Ok(None);
        }
        blocking(|| {
            let heard = Arc::<Heard>::default();
            let hears = Arc::clone(&heard);
            let browser = Browser::new(LUMILIO, move |found| hears.hear(found));
            let mut searches = locked(&SEARCHES);
            let search = searches.last_key_value().map_or(0, |(last, _)| last + 1);
            searches.insert(search, (browser, heard));
            Some(search)
        })
        .await
        .map_err(|error| error.to_string())
    }

    /// The Servers a search has found. At once without `seen`; with the version
    /// they were last read at, once they have changed, or the same again after a
    /// while. None once the search has ended.
    pub async fn servers(search: u32, seen: Option<f64>) -> Result<Option<NearbyServers>, String> {
        let heard = locked(&SEARCHES).get(&search).map(|(_, heard)| Arc::clone(heard));
        let Some(heard) = heard else { return Ok(None) };
        blocking(move || heard.after(seen.map(|version| version as u32))).await.map_err(|error| error.to_string())
    }

    /// Ends a search.
    pub async fn stop(search: u32) -> Result<(), String> {
        blocking(move || {
            let ended = locked(&SEARCHES).remove(&search);
            if let Some((_browser, heard)) = ended {
                heard.end();
            }
        })
        .await
        .map_err(|error| error.to_string())
    }
}

/// A name without what would change the text around it: line breaks, and marks
/// that turn the direction of writing.
fn shown(name: &str) -> String {
    let turns = |c| matches!(c, '\u{200e}' | '\u{200f}' | '\u{2028}'..='\u{202e}' | '\u{2066}'..='\u{2069}');
    name.chars().filter(|&c| !c.is_control() && !turns(c)).take(NAME).collect::<String>().trim().to_owned()
}

impl Heard {
    fn hear(&self, found: Vec<Found>) {
        // The one this app runs is offered as this computer's.
        let servers = found
            .into_iter()
            .filter(|found| !found.own && !found.address.ip().is_loopback())
            .map(|Found { name, address, txt, .. }| NearbyServer {
                // A Server on Linux puts an id after its computer's name.
                name: txt.get("name").map(|name| shown(name)).filter(|name| !name.is_empty()).unwrap_or_else(|| shown(&name)),
                address: address.to_string(),
            })
            .collect();
        let mut now = locked(&self.now);
        now.version += 1;
        now.servers = servers;
        self.changed.notify_all();
    }

    fn end(&self) {
        locked(&self.now).ended = true;
        self.changed.notify_all();
    }

    fn after(&self, seen: Option<u32>) -> Option<NearbyServers> {
        let (now, _) = self
            .changed
            .wait_timeout_while(locked(&self.now), HOLD, |now| seen == Some(now.version) && !now.ended)
            .unwrap_or_else(PoisonError::into_inner);
        (!now.ended).then(|| NearbyServers { version: now.version.into(), servers: now.servers.clone() })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_name_stays_in_its_place() {
        assert_eq!(shown(" Ann's\nMac\u{202e} 客厅 "), "Ann'sMac 客厅");
        assert_eq!(shown(&"长".repeat(100)).chars().count(), NAME);
    }

    #[test]
    fn what_is_read_is_the_servers_of_others_by_what_they_call_themselves() {
        let found = |name: &str, txt: &[(&str, &str)], own| Found {
            name: name.into(),
            address: "192.168.1.5:6680".parse().unwrap(),
            txt: txt.iter().map(|&(key, value)| (key.into(), value.into())).collect(),
            own,
        };
        let heard = Arc::<Heard>::default();
        assert_eq!(heard.after(None), Some(NearbyServers { version: 0., servers: vec![] }));
        let waits = Arc::clone(&heard);
        let answer = std::thread::spawn(move || waits.after(Some(0)));
        heard.hear(vec![found("nas-0a1b2c3d", &[("name", "nas")], false), found("Ann's Mac", &[], false), found("This Mac", &[], true)]);
        let names: Vec<_> = answer.join().unwrap().unwrap().servers.into_iter().map(|server| server.name).collect();
        assert_eq!(names, ["nas", "Ann's Mac"]);
        assert_eq!(heard.after(Some(0)).unwrap().version, 1.);
        let waits = Arc::clone(&heard);
        let answer = std::thread::spawn(move || waits.after(Some(1)));
        heard.end();
        assert_eq!(answer.join().unwrap(), None);
    }
}
