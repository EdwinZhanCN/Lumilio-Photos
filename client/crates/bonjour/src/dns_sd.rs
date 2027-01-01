//! `dns_sd.h`, the C interface of the system's mDNS responder, from libSystem.
//!
//! An operation is a connection to the responder; its callback runs inside
//! `DNSServiceProcessResult`, on the thread that calls it, here only
//! [`Operations::next`]. So a callback never runs beside the code that owns what
//! it writes to.
use super::{
    Found,
    services::{Instance, Location, OWN, Services, txt},
};
use std::{
    collections::hash_map::RandomState,
    ffi::{CStr, CString, c_char, c_int, c_void},
    fmt,
    hash::BuildHasher,
    io::{self, Read},
    net::Ipv4Addr,
    os::fd::AsRawFd,
    os::unix::net::UnixStream,
    ptr::{null, null_mut},
    sync::LazyLock,
    thread::{self, JoinHandle},
    time::Duration,
};

pub const AVAILABLE: bool = true;

/// Before the system is asked again after it refused or its responder ended.
/// The user may have allowed the local network since.
const AGAIN: Duration = Duration::from_secs(10);

/// What this process's announcements are known by.
static ID: LazyLock<String> = LazyLock::new(|| format!("{:016x}", RandomState::new().hash_one(0)));

/// The thread of a browse or an announcement. Dropping it ends both.
pub struct Running {
    end: Option<UnixStream>,
    thread: Option<JoinHandle<()>>,
}

impl Drop for Running {
    fn drop(&mut self) {
        drop(self.end.take());
        if let Some(thread) = self.thread.take() {
            let _ = thread.join();
        }
    }
}

fn run(name: &str, work: impl FnOnce(UnixStream) + Send + 'static) -> Running {
    let started = UnixStream::pair().and_then(|(end, ended)| {
        let thread = thread::Builder::new().name(name.into()).spawn(move || work(ended))?;
        Ok(Running { end: Some(end), thread: Some(thread) })
    });
    started.unwrap_or_else(|error| {
        log::warn!("mDNS: {name}: {error}");
        Running { end: None, thread: None }
    })
}

pub fn browse(service: &'static str, mut heard: Box<dyn FnMut(Vec<Found>) + Send>) -> Running {
    run("mdns-browse", move |mut ended| {
        let mut last = Vec::new();
        again(&mut ended, "look for services", |ended| {
            let mut services = Services::default();
            let mut operations = Operations::default();
            let mut asked = Vec::new();
            operations.browse(service)?;
            while let Some(events) = operations.next(ended)? {
                for event in events {
                    match event {
                        Event::Came(instance, domain) => {
                            if services.came(instance.clone()) {
                                asked.push((instance.clone(), operations.resolve(instance, service, &domain)));
                            }
                        }
                        Event::Went(instance) => {
                            services.went(&instance);
                            operations.forget(&instance);
                        }
                        Event::Located(instance, location) => {
                            // The system asks that a resolve ends with its answer.
                            operations.forget(&instance);
                            asked.push((instance.clone(), operations.addresses(instance.clone(), &location.host)));
                            services.located(&instance, location);
                        }
                        Event::Failed(instance, refused) => asked.push((instance, Err(refused))),
                        Event::Address(instance, address, there) => services.addressed(&instance, address, there),
                        Event::Announced(_) => {}
                    }
                    // One that cannot be followed is left out until it comes
                    // again. A responder that ended fails the browse, too.
                    for (instance, answer) in asked.drain(..) {
                        if let Err(refused) = answer {
                            log::info!("mDNS: could not follow {instance:?}: {refused}");
                            services.went(&instance);
                            operations.forget(&instance);
                        }
                    }
                }
                let found = services.found(&ID);
                if found != last {
                    last.clone_from(&found);
                    heard(found);
                }
            }
            Ok(())
        });
    })
}

pub fn announce(service: &'static str, port: u16) -> Running {
    run("mdns-announce", move |mut ended| {
        again(&mut ended, "announce a service", |ended| {
            let mut operations = Operations::default();
            operations.register(service, port)?;
            while let Some(events) = operations.next(ended)? {
                for event in events {
                    if let Event::Announced(name) = event {
                        log::info!("announced on the local network as {name}");
                    }
                }
            }
            Ok(())
        });
    })
}

/// Does `work` until `ended` closes, again after a while when it fails. Of a
/// failure that stays the same only the first is logged.
fn again(ended: &mut UnixStream, what: &str, mut work: impl FnMut(&mut UnixStream) -> Result<(), Refused>) {
    let mut said = None;
    while let Err(refused) = work(ended) {
        if said != Some(refused.0) {
            log::warn!("mDNS: could not {what}: {refused}");
            said = Some(refused.0);
        }
        let _ = ended.set_read_timeout(Some(AGAIN));
        match ended.read(&mut [0]) {
            Err(error) if matches!(error.kind(), io::ErrorKind::WouldBlock | io::ErrorKind::TimedOut | io::ErrorKind::Interrupted) => {}
            _ => return,
        }
    }
}

/// An error code of `dns_sd.h`.
#[derive(Debug)]
struct Refused(i32);

impl fmt::Display for Refused {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self.0 {
            POLICY_DENIED => write!(f, "the user does not let this app use the local network"),
            code => write!(f, "dns_sd error {code}"),
        }
    }
}

enum Event {
    Came(Instance, CString),
    Went(Instance),
    Located(Instance, Location),
    Address(Instance, Ipv4Addr, bool),
    /// What was asked about an instance was not answered.
    Failed(Instance, Refused),
    Announced(String),
}

/// What a callback writes to.
struct Heard {
    /// Whom the operation is about; none for a browse and an announcement.
    instance: Option<Instance>,
    events: Vec<Event>,
    error: i32,
}

impl Heard {
    fn about(&mut self, event: impl FnOnce(Instance) -> Event) {
        self.events.extend(self.instance.clone().map(event));
    }
}

struct Operation {
    service: ServiceRef,
    /// From `Box::into_raw`; the responder's callbacks have the same pointer.
    heard: *mut Heard,
}

impl Operation {
    /// Starts an operation with `call`, which gets where to put it and what its
    /// callback is given.
    fn start(instance: Option<Instance>, call: impl FnOnce(*mut ServiceRef, *mut c_void) -> i32) -> Result<Self, Refused> {
        let heard = Box::into_raw(Box::new(Heard { instance, events: Vec::new(), error: 0 }));
        let mut service = null_mut();
        let error = call(&raw mut service, heard.cast());
        if error == 0 {
            return Ok(Self { service, heard });
        }
        // SAFETY: the operation did not start, so nothing else has the pointer.
        drop(unsafe { Box::from_raw(heard) });
        Err(Refused(error))
    }

    /// Reads what the responder has sent; only when its socket is readable, for
    /// it blocks otherwise. A failure about an instance is an event, for the
    /// others are not concerned.
    fn read(&mut self) -> Result<Vec<Event>, Refused> {
        // SAFETY: `service` is live until the drop. The callbacks write to
        // `heard` only during this call, and no reference to it exists then.
        let error = unsafe { DNSServiceProcessResult(self.service) };
        // SAFETY: made by `start`, freed by the drop; no callback runs now.
        let heard = unsafe { &mut *self.heard };
        match [error, heard.error].into_iter().find(|&code| code != 0) {
            Some(code) => match &heard.instance {
                Some(instance) => Ok(vec![Event::Failed(instance.clone(), Refused(code))]),
                None => Err(Refused(code)),
            },
            None => Ok(std::mem::take(&mut heard.events)),
        }
    }

    fn is_about(&self, instance: &Instance) -> bool {
        // SAFETY: as in `read`.
        unsafe { &*self.heard }.instance.as_ref() == Some(instance)
    }
}

impl Drop for Operation {
    fn drop(&mut self) {
        // SAFETY: `service` is live, and after this no callback has `heard`.
        unsafe {
            DNSServiceRefDeallocate(self.service);
            drop(Box::from_raw(self.heard));
        }
    }
}

#[derive(Default)]
struct Operations(Vec<Operation>);

impl Operations {
    /// Waits for the responder. `None` once `ended` closes.
    fn next(&mut self, ended: &UnixStream) -> Result<Option<Vec<Event>>, Refused> {
        let readable = |fd: c_int| libc::pollfd { fd, events: libc::POLLIN, revents: 0 };
        let mut polled = vec![readable(ended.as_raw_fd())];
        // SAFETY: every operation here is live.
        polled.extend(self.0.iter().map(|operation| readable(unsafe { DNSServiceRefSockFD(operation.service) })));
        // SAFETY: `polled` is as long as said.
        if unsafe { libc::poll(polled.as_mut_ptr(), polled.len() as libc::nfds_t, -1) } < 0 {
            return match io::Error::last_os_error() {
                // By a signal: the caller comes back.
                error if error.kind() == io::ErrorKind::Interrupted => Ok(Some(Vec::new())),
                error => {
                    log::warn!("mDNS: poll: {error}");
                    Err(Refused(UNKNOWN))
                }
            };
        }
        if polled[0].revents != 0 {
            return Ok(None);
        }
        let mut events = Vec::new();
        for (operation, polled) in self.0.iter_mut().zip(&polled[1..]) {
            if polled.revents != 0 {
                events.extend(operation.read()?);
            }
        }
        Ok(Some(events))
    }

    fn forget(&mut self, instance: &Instance) {
        self.0.retain(|operation| !operation.is_about(instance));
    }

    fn browse(&mut self, service: &str) -> Result<(), Refused> {
        let service = c_string(service)?;
        // SAFETY: the strings outlive the call, which copies them.
        let operation = Operation::start(None, |to, context| unsafe {
            DNSServiceBrowse(to, 0, 0, service.as_ptr(), null(), came_or_went, context)
        })?;
        self.0.push(operation);
        Ok(())
    }

    fn resolve(&mut self, instance: Instance, service: &str, domain: &CStr) -> Result<(), Refused> {
        let (name, service, interface) = (instance.name.clone(), c_string(service)?, instance.interface);
        // SAFETY: as in `browse`.
        let operation = Operation::start(Some(instance), |to, context| unsafe {
            DNSServiceResolve(to, 0, interface, name.as_ptr(), service.as_ptr(), domain.as_ptr(), located, context)
        })?;
        self.0.push(operation);
        Ok(())
    }

    /// Follows the IPv4 addresses of an instance's host: they change with its
    /// network, and the instance does not go then.
    fn addresses(&mut self, instance: Instance, host: &CStr) -> Result<(), Refused> {
        let interface = instance.interface;
        // SAFETY: as in `browse`.
        let operation = Operation::start(Some(instance), |to, context| unsafe {
            DNSServiceQueryRecord(to, LONG_LIVED, interface, host.as_ptr(), TYPE_A, CLASS_IN, addressed, context)
        })?;
        self.0.push(operation);
        Ok(())
    }

    fn register(&mut self, service: &str, port: u16) -> Result<(), Refused> {
        let service = c_string(service)?;
        let entry = format!("{OWN}={}", *ID);
        let mut record = vec![entry.len() as u8];
        record.extend(entry.bytes());
        // Without a name it is the computer's, with a number when it is taken.
        // SAFETY: as in `browse`; the record, too, is copied.
        let operation = Operation::start(None, |to, context| unsafe {
            DNSServiceRegister(
                to,
                0,
                0,
                null(),
                service.as_ptr(),
                null(),
                null(),
                port.to_be(),
                record.len() as u16,
                record.as_ptr().cast(),
                announced,
                context,
            )
        })?;
        self.0.push(operation);
        Ok(())
    }
}

fn c_string(text: &str) -> Result<CString, Refused> {
    CString::new(text).map_err(|_| Refused(BAD_PARAM))
}

/// What an operation's callback writes to; `None` when it reports an error,
/// which is kept.
///
/// # Safety
/// `context` must be the one a live [`Operation`] was started with.
unsafe fn heard<'a>(context: *mut c_void, error: i32) -> Option<&'a mut Heard> {
    // SAFETY: the caller's; no other reference exists while a callback runs.
    let heard = unsafe { &mut *context.cast::<Heard>() };
    if error == 0 {
        return Some(heard);
    }
    heard.error = error;
    None
}

unsafe extern "C" fn came_or_went(
    _: ServiceRef,
    flags: u32,
    interface: u32,
    error: i32,
    name: *const c_char,
    _: *const c_char,
    domain: *const c_char,
    context: *mut c_void,
) {
    // SAFETY: the responder gives back the context, and C strings unless there
    // is an error.
    unsafe {
        let Some(heard) = heard(context, error) else { return };
        let instance = Instance { name: CStr::from_ptr(name).into(), interface };
        heard.events.push(if flags & ADDED != 0 { Event::Came(instance, CStr::from_ptr(domain).into()) } else { Event::Went(instance) });
    }
}

unsafe extern "C" fn located(
    _: ServiceRef,
    _: u32,
    _: u32,
    error: i32,
    _: *const c_char,
    host: *const c_char,
    port: u16,
    length: u16,
    record: *const u8,
    context: *mut c_void,
) {
    // SAFETY: as in `came_or_went`; the record is as long as said.
    unsafe {
        let Some(heard) = heard(context, error) else { return };
        let record = if length == 0 { &[] } else { std::slice::from_raw_parts(record, length.into()) };
        let location = Location { host: CStr::from_ptr(host).into(), port: u16::from_be(port), txt: txt(record) };
        heard.about(|instance| Event::Located(instance, location));
    }
}

unsafe extern "C" fn addressed(
    _: ServiceRef,
    flags: u32,
    _: u32,
    error: i32,
    _: *const c_char,
    kind: u16,
    _: u16,
    length: u16,
    record: *const c_void,
    _: u32,
    context: *mut c_void,
) {
    // SAFETY: as in `located`.
    unsafe {
        let Some(heard) = heard(context, error) else { return };
        if kind == TYPE_A && length == 4 {
            let address = Ipv4Addr::from(record.cast::<[u8; 4]>().read_unaligned());
            heard.about(|instance| Event::Address(instance, address, flags & ADDED != 0));
        }
    }
}

unsafe extern "C" fn announced(_: ServiceRef, _: u32, error: i32, name: *const c_char, _: *const c_char, _: *const c_char, context: *mut c_void) {
    // SAFETY: as in `came_or_went`.
    unsafe {
        let Some(heard) = heard(context, error) else { return };
        heard.events.push(Event::Announced(CStr::from_ptr(name).to_string_lossy().into_owned()));
    }
}

type ServiceRef = *mut c_void;
const ADDED: u32 = 0x2;
const LONG_LIVED: u32 = 0x100;
const TYPE_A: u16 = 1;
const CLASS_IN: u16 = 1;
const UNKNOWN: i32 = -65537;
const BAD_PARAM: i32 = -65540;
const POLICY_DENIED: i32 = -65570;

type BrowseReply = unsafe extern "C" fn(ServiceRef, u32, u32, i32, *const c_char, *const c_char, *const c_char, *mut c_void);
type ResolveReply = unsafe extern "C" fn(ServiceRef, u32, u32, i32, *const c_char, *const c_char, u16, u16, *const u8, *mut c_void);
type QueryReply = unsafe extern "C" fn(ServiceRef, u32, u32, i32, *const c_char, u16, u16, u16, *const c_void, u32, *mut c_void);
type RegisterReply = unsafe extern "C" fn(ServiceRef, u32, i32, *const c_char, *const c_char, *const c_char, *mut c_void);

unsafe extern "C" {
    fn DNSServiceRefSockFD(service: ServiceRef) -> c_int;
    fn DNSServiceProcessResult(service: ServiceRef) -> i32;
    fn DNSServiceRefDeallocate(service: ServiceRef);
    fn DNSServiceBrowse(
        to: *mut ServiceRef,
        flags: u32,
        interface: u32,
        kind: *const c_char,
        domain: *const c_char,
        reply: BrowseReply,
        context: *mut c_void,
    ) -> i32;
    fn DNSServiceResolve(
        to: *mut ServiceRef,
        flags: u32,
        interface: u32,
        name: *const c_char,
        kind: *const c_char,
        domain: *const c_char,
        reply: ResolveReply,
        context: *mut c_void,
    ) -> i32;
    fn DNSServiceQueryRecord(
        to: *mut ServiceRef,
        flags: u32,
        interface: u32,
        name: *const c_char,
        kind: u16,
        class: u16,
        reply: QueryReply,
        context: *mut c_void,
    ) -> i32;
    fn DNSServiceRegister(
        to: *mut ServiceRef,
        flags: u32,
        interface: u32,
        name: *const c_char,
        kind: *const c_char,
        domain: *const c_char,
        host: *const c_char,
        port: u16,
        length: u16,
        record: *const c_void,
        reply: RegisterReply,
        context: *mut c_void,
    ) -> i32;
}
