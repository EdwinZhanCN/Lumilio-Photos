//! `windns.h`, the DNS client of Windows 10 and later, which does the computer's
//! mDNS.
//!
//! Windows answers on threads of its own, also after an operation was cancelled.
//! So its callbacks get no pointer but the number of a listener, and what they
//! say to one that has ended is dropped.
use super::{
    Found, ID,
    rounds::{Data, Record, Rounds},
    services::OWN,
};
use std::{
    collections::BTreeMap,
    ffi::c_void,
    fmt,
    net::Ipv4Addr,
    ptr::{null, null_mut},
    sync::{
        Mutex, MutexGuard, PoisonError,
        mpsc::{Receiver, RecvTimeoutError, Sender, channel},
    },
    thread::{self, JoinHandle},
    time::{Duration, Instant},
};

pub const AVAILABLE: bool = true;

/// How long one browse goes on before the next (see `rounds`).
const ROUND: Duration = Duration::from_secs(60);
/// Before the system is asked again after it refused.
const AGAIN: Duration = Duration::from_secs(10);
/// From a change of this computer's addresses until the system is asked again:
/// Windows makes sure of a new address first.
const SETTLED: Duration = Duration::from_secs(3);
/// How long the end of an announcement waits for each of Windows' answers, which
/// take a millisecond.
const PATIENCE: Duration = Duration::from_secs(2);

enum Message {
    /// A response to a browse.
    Response(Vec<Record>),
    /// The service was announced, by the name that it has here, or taken back.
    Done(Instance),
    Failed(Refused),
    /// This computer has an address more or less.
    Moved,
    End,
}

static LISTENERS: Mutex<(usize, BTreeMap<usize, Sender<Message>>)> = Mutex::new((0, BTreeMap::new()));

fn listeners() -> MutexGuard<'static, (usize, BTreeMap<usize, Sender<Message>>)> {
    LISTENERS.lock().unwrap_or_else(PoisonError::into_inner)
}

/// The thread of a browse or an announcement. Dropping it ends both.
pub struct Running {
    listener: usize,
    thread: Option<JoinHandle<()>>,
}

impl Drop for Running {
    fn drop(&mut self) {
        tell(self.listener as *mut c_void, Message::End);
        if let Some(thread) = self.thread.take() {
            let _ = thread.join();
        }
        listeners().1.remove(&self.listener);
    }
}

fn run(name: &str, work: impl FnOnce(usize, Receiver<Message>) + Send + 'static) -> Running {
    let (tell, hear) = channel();
    let listener = {
        let mut listeners = listeners();
        listeners.0 += 1;
        let listener = listeners.0;
        listeners.1.insert(listener, tell);
        listener
    };
    let thread = thread::Builder::new().name(name.into()).spawn(move || {
        let _moves = Moves::start(listener);
        work(listener, hear);
    });
    let thread = thread.inspect_err(|error| log::warn!("mDNS: {name}: {error}")).ok();
    Running { listener, thread }
}

/// Tells the listener whose number is the `context` of a callback.
fn tell(context: *mut c_void, message: Message) {
    if let Some(listener) = listeners().1.get(&(context as usize)) {
        let _ = listener.send(message);
    }
}

pub fn browse(service: &'static str, mut heard: Box<dyn FnMut(Vec<Found>) + Send>) -> Running {
    run("mdns-browse", move |listener, hear| {
        let mut failures = Failures::new("look for services");
        let mut rounds = Rounds::default();
        let mut last = Vec::new();
        loop {
            let browse = Browse::start(service, listener);
            let mut end = Instant::now() + if browse.is_ok() { ROUND } else { AGAIN };
            if let Err(refused) = &browse {
                failures.say(*refused);
            }
            loop {
                let found = rounds.found(&ID);
                if found != last {
                    last.clone_from(&found);
                    heard(found);
                }
                let first = match hear.recv_timeout(end.saturating_duration_since(Instant::now())) {
                    Ok(message) => message,
                    Err(RecvTimeoutError::Timeout) => break,
                    Err(RecvTimeoutError::Disconnected) => return,
                };
                // All there is at once, so a busy network delays nothing.
                for message in std::iter::once(first).chain(hear.try_iter()) {
                    match message {
                        Message::Response(records) => rounds.heard(service, &records),
                        Message::Failed(refused) => {
                            failures.say(refused);
                            end = end.min(Instant::now() + AGAIN);
                        }
                        Message::Moved => end = end.min(Instant::now() + SETTLED),
                        Message::Done(_) => {}
                        Message::End => return,
                    }
                }
            }
            drop(browse);
            rounds.next();
        }
    })
}

pub fn announce(service: &'static str, port: u16) -> Running {
    run("mdns-announce", move |listener, hear| {
        let mut failures = Failures::new("announce a service");
        loop {
            match hold(service, port, listener, &hear) {
                Ok(Held::Moved) => continue,
                Ok(Held::Ended) => return,
                Err(refused) => failures.say(refused),
            }
            let end = Instant::now() + AGAIN;
            loop {
                match hear.recv_timeout(end.saturating_duration_since(Instant::now())) {
                    Ok(Message::End) | Err(RecvTimeoutError::Disconnected) => return,
                    Ok(_) => {}
                    Err(RecvTimeoutError::Timeout) => break,
                }
            }
        }
    })
}

/// Why an announcement was taken back.
enum Held {
    Ended,
    Moved,
}

/// Announces the service until the end, or until this computer's addresses
/// change: Windows forgets what is announced when the network goes, and does not
/// announce in the next what it was given without one.
fn hold(service: &str, port: u16, listener: usize, hear: &Receiver<Message>) -> Result<Held, Refused> {
    let mut registration = Registration::start(service, port, listener)?;
    let mut announced = None;
    let mut settled: Option<Instant> = None;
    let held = loop {
        let message = match settled {
            Some(at) => hear.recv_timeout(at.saturating_duration_since(Instant::now())),
            None => hear.recv().map_err(RecvTimeoutError::from),
        };
        match message {
            Ok(Message::Done(instance)) => {
                log::info!("announced on the local network as {}", instance.name());
                announced = Some(instance);
            }
            Ok(Message::Failed(refused)) => return Err(refused),
            Ok(Message::Moved) => settled = Some(Instant::now() + SETTLED),
            Ok(Message::Response(_)) => {}
            Err(RecvTimeoutError::Timeout) => break Held::Moved,
            Ok(Message::End) | Err(RecvTimeoutError::Disconnected) => break Held::Ended,
        }
    };
    let ended = match announced {
        Some(instance) => registration.take_back(instance, hear),
        None => registration.cancel(hear),
    };
    if let Err(refused) = ended {
        log::info!("mDNS: could not take the announcement back: {refused}");
        // Windows may still use it.
        std::mem::forget(registration);
    }
    Ok(held)
}

/// What Windows says of the end of an announcement.
fn answer(hear: &Receiver<Message>) -> Result<Instance, Refused> {
    let end = Instant::now() + PATIENCE;
    loop {
        match hear.recv_timeout(end.saturating_duration_since(Instant::now())) {
            Ok(Message::Done(instance)) => return Ok(instance),
            Ok(Message::Failed(refused)) => return Err(refused),
            Ok(Message::Response(_) | Message::Moved | Message::End) => {}
            Err(_) => return Err(Refused(TIMEOUT)),
        }
    }
}

/// Logs what fails; of a failure that stays the same only the first.
struct Failures {
    what: &'static str,
    said: Option<Refused>,
}

impl Failures {
    fn new(what: &'static str) -> Self {
        Self { what, said: None }
    }

    fn say(&mut self, refused: Refused) {
        if self.said != Some(refused) {
            log::warn!("mDNS: could not {}: {refused}", self.what);
            self.said = Some(refused);
        }
    }
}

/// A status of `winerror.h`.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
struct Refused(u32);

impl Refused {
    /// Reads how an operation was begun: what was is pending.
    fn unless_pending(status: u32) -> Result<(), Self> {
        if status == PENDING { Ok(()) } else { Err(Self(status)) }
    }
}

impl fmt::Display for Refused {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        std::io::Error::from_raw_os_error(self.0 as i32).fmt(f)
    }
}

/// A browse, which goes on until its drop.
struct Browse {
    cancel: Box<Cancel>,
    /// What the browse was begun with, for as long as it may be read.
    _request: (Box<Request>, Vec<u16>),
}

impl Browse {
    fn start(service: &str, listener: usize) -> Result<Self, Refused> {
        let name = wide(&format!("{service}.local"));
        let request = Box::new(Request { version: 1, interface: 0, name: name.as_ptr(), reply: came_or_went, context: listener as *mut c_void });
        let mut cancel = Box::new(Cancel(null_mut()));
        // SAFETY: both stay where they are until the browse is cancelled.
        Refused::unless_pending(unsafe { DnsServiceBrowse(&*request, &mut *cancel) })?;
        Ok(Self { cancel, _request: (request, name) })
    }
}

impl Drop for Browse {
    fn drop(&mut self) {
        // SAFETY: made by `DnsServiceBrowse`, and cancelled only here.
        unsafe { DnsServiceBrowseCancel(&mut *self.cancel) };
    }
}

/// A service as it was given to Windows, which may read it until it was taken
/// back.
struct Registration {
    request: Box<Register>,
    _asked: Instance,
    announced: Instance,
    cancel: Box<Cancel>,
}

impl Registration {
    fn start(service: &str, port: u16, listener: usize) -> Result<Self, Refused> {
        let computer = computer_name()?;
        let (name, host) = (wide(&format!("{computer}.{service}.local")), wide(&format!("{computer}.local")));
        let (key, value) = (wide(OWN), wide(&ID));
        // Without addresses they are the computer's in each network. A name that
        // is taken gets a number.
        // SAFETY: every string and both arrays outlive the call, which copies
        // them.
        let instance = Instance(unsafe {
            DnsServiceConstructInstance(name.as_ptr(), host.as_ptr(), null(), null(), port, 0, 0, 1, &key.as_ptr(), &value.as_ptr())
        });
        if instance.0.is_null() {
            return Err(Refused(OUT_OF_MEMORY));
        }
        let request = Box::new(Register {
            version: 1,
            interface: 0,
            instance: instance.0,
            reply: registered,
            context: listener as *mut c_void,
            credentials: null_mut(),
            unicast: 0,
        });
        let mut registration = Self { request, _asked: instance, announced: Instance(null_mut()), cancel: Box::new(Cancel(null_mut())) };
        // SAFETY: both stay where they are until the service was taken back.
        Refused::unless_pending(unsafe { DnsServiceRegister(&*registration.request, &mut *registration.cancel) })?;
        Ok(registration)
    }

    /// Ends a registration that was not answered yet.
    fn cancel(&mut self, hear: &Receiver<Message>) -> Result<(), Refused> {
        // SAFETY: made by `DnsServiceRegister`, and cancelled only once.
        unsafe { DnsServiceRegisterCancel(&mut *self.cancel) };
        match answer(hear) {
            // The answer came first.
            Ok(instance) => self.take_back(instance, hear),
            Err(Refused(TIMEOUT)) => Err(Refused(TIMEOUT)),
            Err(_) => Ok(()),
        }
    }

    /// Takes the service back: the others in the network hear that it goes. It
    /// goes by the name that Windows gave it. The one that was asked for may be
    /// another's.
    fn take_back(&mut self, announced: Instance, hear: &Receiver<Message>) -> Result<(), Refused> {
        if !announced.0.is_null() {
            self.request.instance = announced.0;
            self.announced = announced;
        }
        // SAFETY: the request stays where it is until the answer.
        let begun = Refused::unless_pending(unsafe { DnsServiceDeRegister(&*self.request, null_mut()) });
        match begun.and_then(|()| answer(hear)) {
            // The network it was announced in is gone.
            Ok(_) | Err(Refused(NO_RECORD)) => Ok(()),
            Err(refused) => Err(refused),
        }
    }
}

/// An instance that Windows made, or null.
struct Instance(*mut ServiceInstance);

// SAFETY: memory that belongs to no thread.
unsafe impl Send for Instance {}

impl Instance {
    fn name(&self) -> String {
        // SAFETY: null or an instance, whose name ends with a zero.
        unsafe { self.0.as_ref().map_or_else(String::new, |instance| string(instance.name)) }
    }
}

impl Drop for Instance {
    fn drop(&mut self) {
        if !self.0.is_null() {
            // SAFETY: made by Windows, and freed only here.
            unsafe { DnsServiceFreeInstance(self.0) };
        }
    }
}

/// Has the listener told when this computer's addresses change, until its drop.
struct Moves(*mut c_void);

impl Moves {
    fn start(listener: usize) -> Self {
        let mut moves = Self(null_mut());
        // SAFETY: the context is a number.
        let status = unsafe { NotifyUnicastIpAddressChange(IPV4, moved, listener as *mut c_void, 0, &mut moves.0) };
        if status != 0 {
            log::warn!("mDNS: could not follow the network's changes: {}", Refused(status));
        }
        moves
    }
}

impl Drop for Moves {
    fn drop(&mut self) {
        if !self.0.is_null() {
            // SAFETY: made by `start`, and cancelled only here.
            unsafe { CancelMibChangeNotify2(self.0) };
        }
    }
}

extern "system" fn moved(context: *mut c_void, _address: *const c_void, change: i32) {
    // Anything else is about an address that stays, such as its lease.
    if matches!(change, ADDED | DELETED) {
        tell(context, Message::Moved);
    }
}

fn computer_name() -> Result<String, Refused> {
    let mut name = [0; 256];
    let mut length = name.len() as u32;
    // SAFETY: the buffer is as long as said.
    if unsafe { GetComputerNameExW(DNS_HOST_NAME, name.as_mut_ptr(), &mut length) } == 0 {
        return Err(Refused(std::io::Error::last_os_error().raw_os_error().unwrap_or_default() as u32));
    }
    Ok(String::from_utf16_lossy(&name[..length as usize]))
}

fn wide(text: &str) -> Vec<u16> {
    text.encode_utf16().chain([0]).collect()
}

/// # Safety
/// `text` must be null or end with a zero.
unsafe fn string(text: *const u16) -> String {
    if text.is_null() {
        return String::new();
    }
    // SAFETY: the caller's: every character up to the zero is there.
    unsafe {
        let length = (0..).take_while(|&at| *text.add(at) != 0).count();
        String::from_utf16_lossy(std::slice::from_raw_parts(text, length))
    }
}

/// # Safety
/// `next` must be null or a list that a callback was given.
unsafe fn records(mut next: *const RawRecord) -> Vec<Record> {
    let mut records = Vec::new();
    while !next.is_null() {
        let record = next;
        // A record may end with its data, before `RawRecord` does, so no
        // reference is made to it.
        // SAFETY: the caller's; a record's type tells which data it has.
        unsafe {
            next = (*record).next;
            let data = match (*record).kind {
                1 => Data::Address(Ipv4Addr::from((*record).data.address)),
                12 => Data::Pointer(string((*record).data.pointer)),
                16 => {
                    let strings = (&raw const (*record).data.text.strings).cast::<*const u16>();
                    Data::Text((0..(*record).data.text.count as usize).map(|at| string(*strings.add(at))).collect())
                }
                33 => Data::Service { host: string((*record).data.service.host), port: (*record).data.service.port },
                _ => continue,
            };
            records.push(Record { name: string((*record).name), ttl: (*record).ttl, data });
        }
    }
    records
}

unsafe extern "system" fn came_or_went(status: u32, context: *mut c_void, list: *mut RawRecord) {
    match status {
        // SAFETY: Windows gives a list, which is this function's to free.
        0 => tell(context, Message::Response(unsafe { records(list) })),
        CANCELLED => {}
        status => tell(context, Message::Failed(Refused(status))),
    }
    if !list.is_null() {
        // SAFETY: as above; nothing of it is kept.
        unsafe { DnsRecordListFree(list, FREE_RECORD_LIST) };
    }
}

extern "system" fn registered(status: u32, context: *mut c_void, instance: *mut ServiceInstance) {
    // Null or an instance, which is this function's to free.
    let instance = Instance(instance);
    tell(context, if status == 0 { Message::Done(instance) } else { Message::Failed(Refused(status)) });
}

const OUT_OF_MEMORY: u32 = 14;
const CANCELLED: u32 = 1223;
const TIMEOUT: u32 = 1460;
const PENDING: u32 = 9506;
const NO_RECORD: u32 = 9701;
/// `AF_INET`.
const IPV4: u16 = 2;
/// `MIB_NOTIFICATION_TYPE`.
const ADDED: i32 = 1;
const DELETED: i32 = 2;
const FREE_RECORD_LIST: i32 = 1;
const DNS_HOST_NAME: i32 = 1;

/// `DNS_SERVICE_CANCEL`.
#[repr(C)]
struct Cancel(*mut c_void);

/// `DNS_SERVICE_BROWSE_REQUEST`.
#[repr(C)]
struct Request {
    version: u32,
    interface: u32,
    name: *const u16,
    reply: unsafe extern "system" fn(u32, *mut c_void, *mut RawRecord),
    context: *mut c_void,
}

/// `DNS_SERVICE_REGISTER_REQUEST`.
#[repr(C)]
struct Register {
    version: u32,
    interface: u32,
    instance: *mut ServiceInstance,
    reply: unsafe extern "system" fn(u32, *mut c_void, *mut ServiceInstance),
    context: *mut c_void,
    credentials: *mut c_void,
    unicast: i32,
}

/// The beginning of `DNS_SERVICE_INSTANCE`, which only Windows makes.
#[repr(C)]
struct ServiceInstance {
    name: *const u16,
}

/// `DNS_RECORDW`.
#[repr(C)]
struct RawRecord {
    next: *const RawRecord,
    name: *const u16,
    kind: u16,
    length: u16,
    flags: u32,
    ttl: u32,
    reserved: u32,
    data: RawData,
}

#[repr(C)]
union RawData {
    address: [u8; 4],
    pointer: *const u16,
    service: RawService,
    text: RawText,
}

/// `DNS_SRV_DATAW`.
#[derive(Clone, Copy)]
#[repr(C)]
struct RawService {
    host: *const u16,
    priority: u16,
    weight: u16,
    port: u16,
}

/// `DNS_TXT_DATAW`, which has as many strings as it says.
#[derive(Clone, Copy)]
#[repr(C)]
struct RawText {
    count: u32,
    strings: [*const u16; 1],
}

#[link(name = "dnsapi")]
unsafe extern "system" {
    fn DnsServiceBrowse(request: *const Request, cancel: *mut Cancel) -> u32;
    fn DnsServiceBrowseCancel(cancel: *mut Cancel) -> u32;
    fn DnsServiceConstructInstance(
        name: *const u16,
        host: *const u16,
        ipv4: *const u32,
        ipv6: *const c_void,
        port: u16,
        priority: u16,
        weight: u16,
        properties: u32,
        keys: *const *const u16,
        values: *const *const u16,
    ) -> *mut ServiceInstance;
    fn DnsServiceFreeInstance(instance: *mut ServiceInstance);
    fn DnsServiceRegister(request: *const Register, cancel: *mut Cancel) -> u32;
    fn DnsServiceRegisterCancel(cancel: *mut Cancel) -> u32;
    fn DnsServiceDeRegister(request: *const Register, cancel: *mut Cancel) -> u32;
    fn DnsRecordListFree(list: *mut RawRecord, kind: i32);
}

#[link(name = "iphlpapi")]
unsafe extern "system" {
    fn NotifyUnicastIpAddressChange(
        family: u16,
        reply: extern "system" fn(*mut c_void, *const c_void, i32),
        context: *mut c_void,
        initial: u8,
        handle: *mut *mut c_void,
    ) -> u32;
    fn CancelMibChangeNotify2(handle: *mut c_void) -> u32;
}

#[link(name = "kernel32")]
unsafe extern "system" {
    fn GetComputerNameExW(kind: i32, name: *mut u16, length: *mut u32) -> i32;
}
