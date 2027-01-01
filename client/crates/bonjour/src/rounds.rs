//! What is there by a system that tells of a service whenever it hears of it and
//! of its goodbye, but not of one that ends without a word: Windows forgets that
//! one with its records and does not say so. So a browse is begun again and
//! again. Windows tells each what it still knows and asks the network anew, and a
//! service that neither this round nor the one before has heard of is gone. So is
//! an address: one that a computer gave up without a word stays that long, too.
use super::{
    Found,
    services::{Instance, Location, Services, entries},
};
use std::{ffi::CString, net::Ipv4Addr};

/// A DNS record of a response.
pub struct Record {
    pub name: String,
    /// None left is a goodbye.
    pub ttl: u32,
    pub data: Data,
}

pub enum Data {
    Pointer(String),
    Service { host: String, port: u16 },
    Text(Vec<String>),
    Address(Ipv4Addr),
}

#[derive(Default)]
pub struct Rounds {
    before: Services,
    now: Services,
}

impl Rounds {
    pub fn next(&mut self) {
        self.before = std::mem::take(&mut self.now);
    }

    /// Takes in a response about services of a type such as `_http._tcp`. It
    /// holds all there is to know of an instance (RFC 6763, section 12.1); one
    /// it only names is not followed.
    pub fn heard(&mut self, service: &str, records: &[Record]) {
        let domain = format!("{service}.local");
        for record in records {
            let Data::Pointer(full) = &record.data else { continue };
            if !record.name.eq_ignore_ascii_case(&domain) {
                continue;
            }
            let Some(name) = label(full, &domain).and_then(|name| CString::new(name).ok()) else { continue };
            // Windows does not say which network it heard it in.
            let instance = Instance { name, interface: 0 };
            if record.ttl == 0 {
                self.before.went(&instance);
                self.now.went(&instance);
                continue;
            }
            let Some((host, port)) = of(records, full).find_map(|data| match data {
                Data::Service { host, port } => Some((host, *port)),
                _ => None,
            }) else {
                continue;
            };
            let text = of(records, full).find_map(|data| if let Data::Text(strings) = data { Some(strings.as_slice()) } else { None });
            let Ok(to) = CString::new(host.as_str()) else { continue };
            self.now.came(instance.clone());
            self.now.located(&instance, Location { host: to, port, txt: entries(text.unwrap_or_default()) });
            for record in records.iter().filter(|record| record.name.eq_ignore_ascii_case(host)) {
                if let Data::Address(address) = record.data {
                    self.before.addressed(&instance, address, record.ttl > 0);
                    self.now.addressed(&instance, address, record.ttl > 0);
                }
            }
        }
    }

    pub fn found(&self, own: &str) -> Vec<Found> {
        self.before.joined(&self.now).found(own)
    }
}

/// What the records of a name say that are no goodbye.
fn of<'a>(records: &'a [Record], name: &'a str) -> impl Iterator<Item = &'a Data> {
    records.iter().filter(move |record| record.ttl > 0 && record.name.eq_ignore_ascii_case(name)).map(|record| &record.data)
}

/// What an instance calls itself: its full name without the domain it is in.
fn label<'a>(full: &'a str, domain: &str) -> Option<&'a str> {
    let end = full.len().checked_sub(domain.len())?;
    let name = full.get(..end)?.strip_suffix('.')?;
    (full[end..].eq_ignore_ascii_case(domain) && !name.is_empty()).then_some(name)
}

#[cfg(test)]
mod tests {
    use super::*;

    const SERVICE: &str = "_homenative._tcp";

    fn response(name: &str, ttl: u32, addresses: &[[u8; 4]]) -> Vec<Record> {
        let (full, host) = (format!("{name}.{SERVICE}.local"), "attic.local".to_owned());
        let record = |name: &str, data| Record { name: name.into(), ttl, data };
        let mut records = vec![
            record("_HomeNative._tcp.local", Data::Pointer(full.clone())),
            record(&full, Data::Service { host, port: 50051 }),
            record(&full, Data::Text(vec!["v=1".into(), "id=a".into()])),
            record("other.local", Data::Address([10, 0, 0, 1].into())),
        ];
        records.extend(addresses.iter().map(|&address| record("Attic.local", Data::Address(address.into()))));
        records
    }

    fn found(rounds: &Rounds) -> Vec<String> {
        rounds.found("a").into_iter().map(|found| format!("{} {} {} {}", found.name, found.address, found.txt["v"], found.own)).collect()
    }

    #[test]
    fn a_service_is_there_until_two_rounds_have_not_heard_of_it() {
        let mut rounds = Rounds::default();
        rounds.heard(SERVICE, &response("Dr. Who", 120, &[[192, 168, 1, 9]]));
        let there = ["Dr. Who 192.168.1.9:50051 1 true"];
        assert_eq!(found(&rounds), there);
        rounds.next();
        assert_eq!(found(&rounds), there);
        // Each network it is in has a response of its own.
        rounds.heard(SERVICE, &response("Dr. Who", 120, &[[192, 168, 1, 10]]));
        assert_eq!(found(&rounds), there);
        rounds.next();
        assert_eq!(found(&rounds), ["Dr. Who 192.168.1.10:50051 1 true"]);
        rounds.next();
        assert!(found(&rounds).is_empty());
    }

    #[test]
    fn an_address_that_is_taken_back_goes_at_once() {
        let mut rounds = Rounds::default();
        rounds.heard(SERVICE, &response("attic", 120, &[[192, 168, 1, 9]]));
        rounds.next();
        let mut moved = response("attic", 120, &[[192, 168, 1, 9], [192, 168, 1, 20]]);
        moved[4].ttl = 0;
        rounds.heard(SERVICE, &moved);
        assert_eq!(found(&rounds), ["attic 192.168.1.20:50051 1 true"]);
    }

    #[test]
    fn a_goodbye_counts_at_once() {
        let mut rounds = Rounds::default();
        rounds.heard(SERVICE, &response("attic", 120, &[[192, 168, 1, 9]]));
        rounds.next();
        rounds.heard(SERVICE, &response("attic", 120, &[[192, 168, 1, 9]]));
        rounds.heard(SERVICE, &response("attic", 0, &[]));
        assert!(found(&rounds).is_empty());
    }

    #[test]
    fn what_is_no_instance_of_the_service_is_left_out() {
        let mut rounds = Rounds::default();
        for name in ["_homenative._tcp.local", "._homenative._tcp.local", "attic._other._tcp.local", "é"] {
            rounds.heard(SERVICE, &[Record { name: format!("{SERVICE}.local"), ttl: 1, data: Data::Pointer(name.into()) }]);
        }
        rounds.heard("_other._tcp", &response("attic", 120, &[[192, 168, 1, 9]]));
        assert!(found(&rounds).is_empty());
        assert_eq!(label("客厅._homenative._tcp.local", "_homenative._tcp.local"), Some("客厅"));
    }
}
