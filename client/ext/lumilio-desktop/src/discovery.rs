//! What the app does on the local network for its server, which does no mDNS of
//! its own then: tells it the Lumi nodes, and announces it while it is shared.
use bonjour::{Announcement, Browser, Found};
use server_process::{Host, LumiNode};
use std::{
    collections::BTreeMap,
    fs, io,
    path::Path,
    sync::mpsc::{Receiver, RecvTimeoutError, channel},
    time::Duration,
};

/// What a Lumi node announces: `lumen.discovery_service_type` of the server's
/// desktop manifest.
const LUMI: &str = "_homenative._tcp";
/// What a Lumilio server announces: server/internal/app/wire_mdns.go.
const LUMILIO: &str = "_lumilio._tcp";
/// The server is told again what it was told: one that restarted itself after
/// a restore knows nothing.
const REPEAT: Duration = Duration::from_secs(60);
/// After the server did not take it.
const AGAIN: Duration = Duration::from_secs(2);

/// What the server reads of a node's announcement.
const READ: [&str; 2] = ["v", "runtime"];
/// As many nodes are kept for the next run.
const KEPT: usize = 64;

/// Ends with its drop.
pub struct Discovery {
    _announcement: Option<Announcement>,
    /// The thread that tells the server ends with it: it has the other end.
    _browser: Browser,
}

impl Discovery {
    /// `home` keeps the nodes for the next start. `shared` is the port the
    /// local network reaches the server on.
    pub fn start(host: Host, home: &Path, shared: Option<u16>) -> Self {
        let (heard, hear) = channel();
        let file = home.join("lumi-nodes.json");
        let tell = move |nodes: &[LumiNode]| host.lumi_nodes(nodes).inspect_err(|error| log::info!("Lumi nodes: {error}")).is_ok();
        if let Err(error) = std::thread::Builder::new().name("lumi-nodes".into()).spawn(move || follow(&hear, &file, tell)) {
            log::warn!("Lumi nodes: {error}");
        }
        Self {
            _announcement: shared.map(|port| Announcement::new(LUMILIO, port)),
            _browser: Browser::new(LUMI, move |found| drop(heard.send(found))),
        }
    }
}

/// Tells the server the nodes, those of earlier runs first, until nothing more
/// can be heard. `tell` answers whether the server took them.
fn follow(hear: &Receiver<Vec<Found>>, file: &Path, tell: impl Fn(&[LumiNode]) -> bool) {
    let mut kept = read(file);
    let mut nodes = Nodes { before: kept.clone(), ..Nodes::default() };
    let mut wait = Duration::ZERO;
    loop {
        match hear.recv_timeout(wait) {
            Ok(found) => {
                nodes.heard(found);
                let keep = nodes.keep();
                if keep != kept {
                    if let Err(error) = write(file, &keep) {
                        log::warn!("{}: {error}", file.display());
                    }
                    kept = keep;
                }
            }
            Err(RecvTimeoutError::Timeout) => {}
            Err(RecvTimeoutError::Disconnected) => return,
        }
        wait = if tell(&nodes.all()) { REPEAT } else { AGAIN };
    }
}

/// The nodes there are, and those there were.
#[derive(Default)]
struct Nodes {
    /// Of earlier runs. One may be there without being heard, where the network
    /// carries no multicast or the user does not let the app look.
    before: Vec<LumiNode>,
    /// Every node heard of in this run, as it was last.
    seen: BTreeMap<String, LumiNode>,
    now: Vec<LumiNode>,
}

impl Nodes {
    fn heard(&mut self, found: Vec<Found>) {
        self.now = found
            .into_iter()
            .map(|Found { name, address, mut txt, .. }| {
                txt.retain(|key, _| READ.contains(&key.as_str()));
                LumiNode { name, address: address.to_string(), txt }
            })
            .collect();
        for node in &self.now {
            if self.seen.len() < KEPT || self.seen.contains_key(&node.name) {
                self.seen.insert(node.name.clone(), node.clone());
            }
        }
    }

    /// What the server is told: a node of an earlier run stays until it is
    /// heard of in this one.
    fn all(&self) -> Vec<LumiNode> {
        let before = self.before.iter().filter(|node| !self.seen.contains_key(&node.name));
        self.now.iter().chain(before).cloned().collect()
    }

    /// What the next run begins with: a run that hears of none forgets none.
    fn keep(&self) -> Vec<LumiNode> {
        if self.seen.is_empty() { self.before.clone() } else { self.seen.values().cloned().collect() }
    }
}

fn read(file: &Path) -> Vec<LumiNode> {
    fs::read(file).ok().and_then(|bytes| serde_json::from_slice(&bytes).ok()).unwrap_or_default()
}

fn write(file: &Path, nodes: &[LumiNode]) -> io::Result<()> {
    let next = file.with_extension("json.next");
    fs::write(&next, serde_json::to_vec(nodes)?)?;
    fs::rename(next, file)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::cell::RefCell;

    fn found(name: &str, last: u8) -> Found {
        Found { name: name.into(), address: std::net::SocketAddrV4::new([192, 168, 1, last].into(), 50051), txt: BTreeMap::new(), own: false }
    }

    fn names(nodes: &[LumiNode]) -> Vec<String> {
        nodes.iter().map(|node| format!("{} {}", node.name, node.address.split(['.', ':']).nth(3).unwrap())).collect()
    }

    /// What a run that hears `found` tells the server, which refuses the first.
    fn run(file: &Path, found: Vec<Vec<Found>>) -> Vec<Vec<String>> {
        let (heard, hear) = channel();
        let told = RefCell::new(Vec::new());
        let left = RefCell::new((Some(heard), found.into_iter()));
        follow(&hear, file, |nodes| {
            told.borrow_mut().push(names(nodes));
            let (heard, found) = &mut *left.borrow_mut();
            match found.next() {
                Some(found) => heard.as_ref().unwrap().send(found).unwrap(),
                None => drop(heard.take()),
            }
            told.borrow().len() > 1
        });
        told.into_inner()
    }

    #[test]
    fn nodes_of_the_last_run_are_told_at_once_and_stay_until_heard_of() {
        let file = std::env::temp_dir().join(format!("lumi-nodes-{}.json", std::process::id()));
        let _ = fs::remove_file(&file);
        let first = run(&file, vec![vec![found("attic", 9)], vec![found("attic", 9), found("study", 4)], vec![found("study", 4)]]);
        assert_eq!(first, [vec![], vec!["attic 9"], vec!["attic 9", "study 4"], vec!["study 4"]]);
        // One that went is kept as it was last.
        let second = run(&file, vec![vec![found("attic", 7)], vec![]]);
        assert_eq!(second, [vec!["attic 9", "study 4"], vec!["attic 7", "study 4"], vec!["study 4"]]);
        // The study was not heard of then, so only the attic is left.
        assert_eq!(run(&file, vec![vec![]]), [["attic 7"], ["attic 7"]]);
        assert_eq!(run(&file, vec![]), [["attic 7"]]);
        fs::remove_file(&file).unwrap();
    }
}
