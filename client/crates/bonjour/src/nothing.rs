//! A system whose mDNS is not used here.
use super::Found;

pub const AVAILABLE: bool = false;

pub struct Running;

pub fn browse(_: &'static str, _: Box<dyn FnMut(Vec<Found>) + Send>) -> Running {
    Running
}

pub fn announce(_: &'static str, _: u16) -> Running {
    Running
}
