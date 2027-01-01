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
/// From a change of the network until it is looked at: a change is many.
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
    /// Something about this computer's addresses changed.
    Moved,
    End,
}

static LISTENERS: Mutex<(usize, BTreeMap<usize, Sender<Message>>)> = Mutex::new((0, BTreeMap::new()));

fn listeners() -> MutexGuard<'static, (usize, BTreeMap<usize, Sender<Message>>)> {
    LISTENERS.lock().unwrap_or_else(PoisonError::into_inner)
}

/// A number that callbacks tell by, until its drop.
struct Listener(usize);

impl Listener {
    fn new(sender: Sender<Message>) -> Self {
        let mut listeners = listeners();
        listeners.0 += 1;
        let number = listeners.0;
        listeners.1.insert(number, sender);
        Self(number)
    }

    fn context(&self) -> *mut c_void {
        self.0 as *mut c_void
    }

    fn leave(&self) {
        listeners().1.remove(&self.0);
    }
}

impl Drop for Listener {
    fn drop(&mut self) {
        self.leave();
    }
}

/// The thread of a browse or an announcement. Dropping it ends both.
pub struct Running {
    end: Sender<Message>,
    thread: Option<JoinHandle<()>>,
}

impl Drop for Running {
    fn drop(&mut self) {
        let _ = self.end.send(Message::End);
        if let Some(thread) = self.thread.take() {
            let _ = thread.join();
        }
    }
}

fn run(name: &str, work: impl FnOnce(Sender<Message>, Receiver<Message>) + Send + 'static) -> Running {
    let (tell, hear) = channel();
    let end = tell.clone();
    let thread = thread::Builder::new().name(name.into()).spawn(move || {
        let _moves = Moves::start(tell.clone());
        work(tell, hear);
    });
    let thread = thread.inspect_err(|error| log::warn!("mDNS: {name}: {error}")).ok();
    Running { end, thread }
}

/// Tells the listener whose number is the `context` of a callback.
fn tell(context: *mut c_void, message: Message) {
    if let Some(listener) = listeners().1.get(&(context as usize)) {
        let _ = listener.send(message);
    }
}

pub fn browse(service: &'static str, mut heard: Box<dyn FnMut(Vec<Found>) + Send>) -> Running {
    run("mdns-browse", move |tell, hear| {
        let listener = Listener::new(tell);
        let mut failures = Failures::new("look for services");
        let mut rounds = Rounds::default();
        let mut last = Vec::new();
        loop {
            let mut network = Network::now();
            let browse = Browse::start(service, &listener);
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
                let wait = network.settled.map_or(end, |settled| settled.min(end));
                let first = match hear.recv_timeout(wait.saturating_duration_since(Instant::now())) {
                    Ok(message) => message,
                    Err(RecvTimeoutError::Timeout) if wait == end || network.is_another() => break,
                    Err(RecvTimeoutError::Timeout) => continue,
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
                        Message::Moved => network.moved(),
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
    run("mdns-announce", move |tell, hear| {
        let mut failures = Failures::new("announce a service");
        loop {
            match hold(service, port, &tell, &hear) {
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

/// Announces the service until the end, or until this computer is in another
/// network: Windows forgets what is announced when the network goes, and does not
/// announce in the next what it was given without one.
fn hold(service: &str, port: u16, tell: &Sender<Message>, hear: &Receiver<Message>) -> Result<Held, Refused> {
    let mut network = Network::now();
    let mut registration = Registration::start(service, port, Listener::new(tell.clone()))?;
    let mut announced = None;
    let mut held = loop {
        let message = match network.settled {
            Some(at) => hear.recv_timeout(at.saturating_duration_since(Instant::now())),
            None => hear.recv().map_err(RecvTimeoutError::from),
        };
        match message {
            Ok(Message::Done(instance)) => {
                log::info!("announced on the local network as {}", instance.name());
                announced = Some(instance);
            }
            Ok(Message::Failed(refused)) if announced.is_none() => return Err(refused),
            Ok(Message::Moved) => network.moved(),
            Ok(Message::Failed(_) | Message::Response(_)) => {}
            Err(RecvTimeoutError::Timeout) if network.is_another() => break Held::Moved,
            Err(RecvTimeoutError::Timeout) => {}
            Ok(Message::End) | Err(RecvTimeoutError::Disconnected) => break Held::Ended,
        }
    };
    let ended = match announced {
        Some(instance) => registration.take_back(instance, hear, &mut held),
        None => registration.cancel(hear, &mut held),
    };
    if let Err(refused) = ended {
        log::info!("mDNS: could not take the announcement back: {refused}");
        registration.listener.leave();
        if hear.try_iter().any(|message| matches!(message, Message::End)) {
            held = Held::Ended;
        }
        // Windows may still use the rest.
        std::mem::forget(registration);
    }
    Ok(held)
}

/// What Windows says of the end of an announcement. All may end meanwhile.
fn answer(hear: &Receiver<Message>, held: &mut Held) -> Result<Instance, Refused> {
    let end = Instant::now() + PATIENCE;
    loop {
        match hear.recv_timeout(end.saturating_duration_since(Instant::now())) {
            Ok(Message::Done(instance)) => return Ok(instance),
            Ok(Message::Failed(refused)) => return Err(refused),
            Ok(Message::End) => *held = Held::Ended,
            Ok(Message::Response(_) | Message::Moved) => {}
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
    fn start(service: &str, listener: &Listener) -> Result<Self, Refused> {
        let name = wide(&format!("{service}.local"));
        let request = Box::new(Request { version: 1, interface: 0, name: name.as_ptr(), reply: came_or_went, context: listener.context() });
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
    /// Its own, so that a late answer is not taken for the next one's.
    listener: Listener,
    request: Box<Register>,
    _asked: Instance,
    announced: Instance,
    cancel: Box<Cancel>,
}

impl Registration {
    fn start(service: &str, port: u16, listener: Listener) -> Result<Self, Refused> {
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
            context: listener.context(),
            credentials: null_mut(),
            unicast: 0,
        });
        let mut registration = Self { listener, request, _asked: instance, announced: Instance(null_mut()), cancel: Box::new(Cancel(null_mut())) };
        // SAFETY: both stay where they are until the service was taken back.
        Refused::unless_pending(unsafe { DnsServiceRegister(&*registration.request, &mut *registration.cancel) })?;
        Ok(registration)
    }

    /// Ends a registration that was not answered yet.
    fn cancel(&mut self, hear: &Receiver<Message>, held: &mut Held) -> Result<(), Refused> {
        // SAFETY: made by `DnsServiceRegister`, and cancelled only once.
        unsafe { DnsServiceRegisterCancel(&mut *self.cancel) };
        match answer(hear, held) {
            // The answer came first.
            Ok(instance) => self.take_back(instance, hear, held),
            Err(Refused(TIMEOUT)) => Err(Refused(TIMEOUT)),
            Err(_) => Ok(()),
        }
    }

    /// Takes the service back: the others in the network hear that it goes. It
    /// goes by the name that Windows gave it. The one that was asked for may be
    /// another's.
    fn take_back(&mut self, announced: Instance, hear: &Receiver<Message>, held: &mut Held) -> Result<(), Refused> {
        if !announced.0.is_null() {
            self.request.instance = announced.0;
            self.announced = announced;
        }
        // SAFETY: the request stays where it is until the answer.
        let begun = Refused::unless_pending(unsafe { DnsServiceDeRegister(&*self.request, null_mut()) });
        match begun.and_then(|()| answer(hear, held)) {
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

/// The addresses by which this computer is in its networks, and when to look at
/// them again.
struct Network {
    addresses: Vec<Ipv4Addr>,
    /// Whether they were others for a moment, which is enough for Windows.
    left: bool,
    settled: Option<Instant>,
}

impl Network {
    fn now() -> Self {
        Self { addresses: addresses(), left: false, settled: None }
    }

    fn moved(&mut self) {
        self.left |= addresses() != self.addresses;
        self.settled.get_or_insert_with(|| Instant::now() + SETTLED);
    }

    fn is_another(&mut self) -> bool {
        self.settled = None;
        self.left || addresses() != self.addresses
    }
}

/// The IPv4 addresses that this computer uses. Windows is still making sure of
/// the others, or has no network for them.
fn addresses() -> Vec<Ipv4Addr> {
    let mut table: *mut AddressTable = null_mut();
    // SAFETY: Windows makes a table, which is this function's to free.
    if unsafe { GetUnicastIpAddressTable(IPV4, &mut table) } != 0 || table.is_null() {
        return Vec::new();
    }
    // SAFETY: the table has as many rows as it says.
    let mut addresses: Vec<_> = unsafe {
        let rows = (&raw const (*table).rows).cast::<AddressRow>();
        (0..(*table).count as usize).map(|at| &*rows.add(at)).filter(|row| row.state == PREFERRED).map(|row| row.address.into()).collect()
    };
    addresses.sort_unstable();
    // SAFETY: nothing of it is kept.
    unsafe { FreeMibTable(table.cast()) };
    addresses
}

/// Has a thread told of every change of this computer's addresses, until its
/// drop.
struct Moves {
    handle: *mut c_void,
    listener: Listener,
}

impl Moves {
    fn start(tell: Sender<Message>) -> Self {
        let mut moves = Self { handle: null_mut(), listener: Listener::new(tell) };
        // SAFETY: the context is a number.
        let status = unsafe { NotifyUnicastIpAddressChange(IPV4, moved, moves.listener.context(), 0, &mut moves.handle) };
        if status != 0 {
            log::warn!("mDNS: could not follow the network's changes: {}", Refused(status));
        }
        moves
    }
}

impl Drop for Moves {
    fn drop(&mut self) {
        if !self.handle.is_null() {
            // SAFETY: made by `start`, and cancelled only here.
            unsafe { CancelMibChangeNotify2(self.handle) };
        }
    }
}

extern "system" fn moved(context: *mut c_void, _address: *const c_void, _change: i32) {
    tell(context, Message::Moved);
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
/// `IpDadStatePreferred`.
const PREFERRED: i32 = 4;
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

/// `MIB_UNICASTIPADDRESS_TABLE`.
#[repr(C)]
struct AddressTable {
    count: u32,
    rows: [AddressRow; 1],
}

/// `MIB_UNICASTIPADDRESS_ROW` with an IPv4 address.
#[repr(C)]
struct AddressRow {
    family: u16,
    port: u16,
    address: [u8; 4],
    _rest: [u8; 20],
    interface: u64,
    interface_index: u32,
    origins: [i32; 2],
    lifetimes: [u32; 2],
    prefix: u8,
    skip_as_source: u8,
    state: i32,
    scope: u32,
    created: i64,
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
    fn GetUnicastIpAddressTable(family: u16, table: *mut *mut AddressTable) -> u32;
    fn FreeMibTable(table: *mut c_void);
    fn CancelMibChangeNotify2(handle: *mut c_void) -> u32;
}

#[link(name = "kernel32")]
unsafe extern "system" {
    fn GetComputerNameExW(kind: i32, name: *mut u16, length: *mut u32) -> i32;
}
