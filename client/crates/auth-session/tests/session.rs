use auth_session::{AuthSession, Error, Memory, Store};
use std::{
    io::{Read, Write},
    net::{TcpListener, TcpStream},
    sync::{
        Arc, Mutex,
        atomic::{AtomicBool, AtomicU32, Ordering},
        mpsc,
    },
    thread,
};

const REFRESH: &str = "/api/v1/auth/refresh";

/// A Server that signs in with a cookie, replaces it at each refresh, and
/// signs the user out when it is shown a replaced one.
struct Server {
    origin: String,
    heads: Arc<Mutex<Vec<String>>>,
    current: Arc<Mutex<Option<u32>>>,
}

impl Server {
    fn start() -> Self {
        let listener = TcpListener::bind("127.0.0.1:0").unwrap();
        let origin = format!("http://{}", listener.local_addr().unwrap());
        let (heads, current) = (Arc::<Mutex<Vec<String>>>::default(), Arc::<Mutex<Option<u32>>>::default());
        let issued = Arc::new(AtomicU32::new(0));
        let server = Self { origin, heads: heads.clone(), current: current.clone() };
        thread::spawn(move || {
            for stream in listener.incoming() {
                let (heads, current, issued) = (heads.clone(), current.clone(), issued.clone());
                thread::spawn(move || {
                    let mut stream = stream.unwrap();
                    while let Some(head) = read_head(&mut stream) {
                        let answer = answer(&head, &current, &issued);
                        heads.lock().unwrap().push(head);
                        if stream.write_all(answer.as_bytes()).is_err() {
                            return;
                        }
                    }
                });
            }
        });
        server
    }

    fn cookies(&self) -> Vec<Option<String>> {
        self.heads.lock().unwrap().iter().map(|head| cookie(head)).collect()
    }

    fn signed_in(&self) -> bool {
        self.current.lock().unwrap().is_some()
    }
}

fn read_head(stream: &mut TcpStream) -> Option<String> {
    let mut bytes = vec![];
    let mut byte = [0];
    while !bytes.ends_with(b"\r\n\r\n") {
        stream.read_exact(&mut byte).ok()?;
        bytes.push(byte[0]);
    }
    let head = String::from_utf8(bytes).unwrap();
    let length = head.lines().find_map(|line| line.to_ascii_lowercase().strip_prefix("content-length: ")?.parse().ok()).unwrap_or(0);
    stream.read_exact(&mut vec![0; length]).ok()?;
    Some(head)
}

fn cookie(head: &str) -> Option<String> {
    head.lines().find_map(|line| Some(line.split_once(": ").filter(|(name, _)| name.eq_ignore_ascii_case("cookie"))?.1.to_owned()))
}

fn answer(head: &str, current: &Mutex<Option<u32>>, issued: &AtomicU32) -> String {
    let path = head.split(' ').nth(1).unwrap();
    let shown = cookie(head).and_then(|cookie| cookie.strip_prefix("lumilio_refresh=")?.parse::<u32>().ok());
    let mut current = current.lock().unwrap();
    let issue = |current: &mut Option<u32>| {
        let next = issued.fetch_add(1, Ordering::Relaxed) + 1;
        *current = Some(next);
        (200, format!("Set-Cookie: other=1; Path=/\r\nSet-Cookie: lumilio_refresh={next}; Path=/api/v1/auth; Max-Age=600; HttpOnly; SameSite=Lax\r\n"))
    };
    let (status, headers) = match path.rsplit('/').next().unwrap() {
        "login" => issue(&mut current),
        "refresh" if shown.is_some() && shown == *current => issue(&mut current),
        "refresh" | "logout" => {
            *current = None;
            (401, "Set-Cookie: lumilio_refresh=; Path=/api/v1/auth; Max-Age=0; HttpOnly\r\n".into())
        }
        "elsewhere" => (307, "Location: http://localhost:1/api/v1/auth/me\r\n".into()),
        _ => (200, "X-Answer: yes\r\n".into()),
    };
    format!("HTTP/1.1 {status} Status\r\n{headers}Content-Length: 2\r\n\r\n{{}}")
}

/// What survives a restart, and can refuse to be written.
#[derive(Clone, Default)]
struct Disk {
    kept: Arc<Memory>,
    full: Arc<AtomicBool>,
}

impl Store for Disk {
    fn read(&self, account: &str) -> Result<Option<String>, String> {
        self.kept.read(account)
    }

    fn write(&self, account: &str, cookie: Option<&str>) -> Result<(), String> {
        if self.full.load(Ordering::Relaxed) {
            return Err("locked".into());
        }
        self.kept.write(account, cookie)
    }
}

fn open(origin: &str, disk: &Disk) -> AuthSession {
    AuthSession::new(origin, origin, Box::new(disk.clone()))
}

fn post(session: &AuthSession, path: &str) -> Result<u16, Error> {
    session.send("POST", path, &[("Content-Type".into(), "application/json".into())], Some("{}")).map(|answer| answer.status)
}

#[test]
fn a_sign_in_outlasts_the_app() {
    let (server, disk) = (Server::start(), Disk::default());
    let first = open(&server.origin, &disk);
    assert_eq!(post(&first, REFRESH).unwrap(), 401);
    assert_eq!(post(&first, "/api/v1/auth/login").unwrap(), 200);
    assert_eq!(post(&first, REFRESH).unwrap(), 200);
    drop(first);
    let second = open(&server.origin, &disk);
    assert_eq!(post(&second, REFRESH).unwrap(), 200);
    assert_eq!(post(&second, REFRESH).unwrap(), 200);
    assert_eq!(server.cookies(), [None, None, Some("lumilio_refresh=1".into()), Some("lumilio_refresh=2".into()), Some("lumilio_refresh=3".into())]);
}

#[test]
fn an_answer_has_no_cookies() {
    let server = Server::start();
    let session = open(&server.origin, &Disk::default());
    let answer = session.send("POST", "/api/v1/auth/login", &[("cookie".into(), "mine=1".into())], Some("{}")).unwrap();
    assert_eq!((answer.status, answer.body.as_str()), (200, "{}"));
    assert!(answer.headers.iter().all(|(name, value)| name != "set-cookie" && !value.contains("lumilio_refresh")), "{:?}", answer.headers);
    let answer = session.send("GET", "/api/v1/auth/me?a=b", &[("X-Mine".into(), "1".into())], None).unwrap();
    assert!(answer.headers.contains(&("x-answer".into(), "yes".into())));
    assert!(server.heads.lock().unwrap()[1].to_ascii_lowercase().contains("x-mine: 1"));
    assert_eq!(server.cookies()[0], None);
}

#[test]
fn requests_at_once_never_show_a_replaced_cookie() {
    let server = Server::start();
    let session = open(&server.origin, &Disk::default());
    post(&session, "/api/v1/auth/login").unwrap();
    thread::scope(|scope| {
        for _ in 0..8 {
            scope.spawn(|| assert_eq!(post(&session, REFRESH).unwrap(), 200));
        }
    });
    assert!(server.signed_in());
}

#[test]
fn a_cookie_that_cannot_be_kept_fails_and_is_kept_later() {
    let (server, disk) = (Server::start(), Disk::default());
    let session = open(&server.origin, &disk);
    post(&session, "/api/v1/auth/login").unwrap();
    disk.full.store(true, Ordering::Relaxed);
    assert!(matches!(post(&session, REFRESH), Err(Error::Store(why)) if why == "locked"));
    // Not sent at all: the store has one the Server has replaced.
    assert!(matches!(post(&session, REFRESH), Err(Error::Store(_))));
    assert_eq!(server.cookies().len(), 2);
    disk.full.store(false, Ordering::Relaxed);
    assert_eq!(post(&session, REFRESH).unwrap(), 200);
    assert_eq!(disk.read(&server.origin).unwrap(), Some("3".into()));
}

#[test]
fn a_store_that_will_not_be_written_is_found_before_the_server_replaces_the_cookie() {
    let (server, disk) = (Server::start(), Disk::default());
    post(&open(&server.origin, &disk), "/api/v1/auth/login").unwrap();
    disk.full.store(true, Ordering::Relaxed);
    let refused = open(&server.origin, &disk);
    assert!(matches!(refused.unlock(), Err(Error::Store(_))));
    assert!(matches!(refused.unlock(), Err(Error::Store(_))));
    drop(refused);
    disk.full.store(false, Ordering::Relaxed);
    let next = open(&server.origin, &disk);
    next.unlock().unwrap();
    assert_eq!(post(&next, REFRESH).unwrap(), 200);
}

/// Refuses a cookie, as a keychain does that the user does not let the app
/// write, but not to take one away.
struct Removable(Disk);

impl Store for Removable {
    fn read(&self, account: &str) -> Result<Option<String>, String> {
        self.0.read(account)
    }

    fn write(&self, account: &str, cookie: Option<&str>) -> Result<(), String> {
        if cookie.is_some() { self.0.write(account, cookie) } else { self.0.kept.write(account, None) }
    }
}

#[test]
fn a_replaced_cookie_is_not_left_for_the_next_start() {
    let (server, disk) = (Server::start(), Disk::default());
    let session = AuthSession::new(&server.origin, &server.origin, Box::new(Removable(disk.clone())));
    post(&session, "/api/v1/auth/login").unwrap();
    disk.full.store(true, Ordering::Relaxed);
    assert!(matches!(post(&session, REFRESH), Err(Error::Store(_))));
    drop(session);
    assert_eq!(disk.read(&server.origin).unwrap(), None);
    // The user's other sessions go on: no replaced cookie was shown.
    assert!(server.signed_in());
}

#[test]
fn signing_out_reaches_the_server_when_the_cookie_cannot_be_kept() {
    let (server, disk) = (Server::start(), Disk::default());
    let session = open(&server.origin, &disk);
    post(&session, "/api/v1/auth/login").unwrap();
    disk.full.store(true, Ordering::Relaxed);
    assert!(post(&session, REFRESH).is_err());
    assert_eq!(post(&session, "/api/v1/auth/csrf").unwrap(), 200);
    assert!(matches!(post(&session, "/api/v1/auth/logout"), Err(Error::Store(_))));
    assert_eq!(server.cookies().last().unwrap(), &Some("lumilio_refresh=2".into()));
    assert!(!server.signed_in());
}

#[test]
fn signing_out_takes_the_cookie_away() {
    let (server, disk) = (Server::start(), Disk::default());
    let session = open(&server.origin, &disk);
    post(&session, "/api/v1/auth/login").unwrap();
    post(&session, "/api/v1/auth/logout").unwrap();
    assert_eq!(disk.read(&server.origin).unwrap(), None);
    // Also when the Server is away.
    post(&session, "/api/v1/auth/login").unwrap();
    session.forget().unwrap();
    assert_eq!(disk.read(&server.origin).unwrap(), None);
    post(&session, REFRESH).unwrap();
    assert_eq!(server.cookies().last().unwrap(), &None);
}

#[test]
fn the_cookie_goes_to_its_own_server_only() {
    let (a, b, disk) = (Server::start(), Server::start(), Disk::default());
    let session = open(&a.origin, &disk);
    post(&session, "/api/v1/auth/login").unwrap();
    assert_eq!(post(&session, "/api/v1/auth/elsewhere").unwrap(), 307);
    for path in ["/api/v1/assets", "@evil.test/api/v1/auth/me", "/api/v1/auth/../assets"] {
        assert!(matches!(post(&session, path), Err(Error::Path(_))), "{path}");
    }
    post(&open(&b.origin, &disk), "/api/v1/auth/me").unwrap();
    assert_eq!(b.cookies(), [None]);
}

#[test]
fn a_server_that_is_away_changes_nothing() {
    let disk = Disk::default();
    let origin = {
        let listener = TcpListener::bind("127.0.0.1:0").unwrap();
        format!("http://{}", listener.local_addr().unwrap())
    };
    disk.write(&origin, Some("7")).unwrap();
    assert!(matches!(post(&open(&origin, &disk), REFRESH), Err(Error::Failed(_))));
    assert_eq!(disk.read(&origin).unwrap(), Some("7".into()));
}

#[test]
fn an_answer_cut_short_still_replaces_the_cookie() {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let origin = format!("http://{}", listener.local_addr().unwrap());
    thread::spawn(move || {
        let (mut stream, _) = listener.accept().unwrap();
        read_head(&mut stream).unwrap();
        stream.write_all(b"HTTP/1.1 200 OK\r\nSet-Cookie: lumilio_refresh=8; Path=/api/v1/auth\r\nContent-Length: 100\r\n\r\n{").unwrap();
    });
    let disk = Disk::default();
    disk.write(&origin, Some("7")).unwrap();
    assert!(matches!(post(&open(&origin, &disk), REFRESH), Err(Error::Failed(_))));
    assert_eq!(disk.read(&origin).unwrap(), Some("8".into()));
}

/// Asks the user before each read: a message allows or refuses it.
struct Asking {
    asked: mpsc::Sender<()>,
    allowed: Mutex<mpsc::Receiver<bool>>,
}

impl Store for Asking {
    fn read(&self, _: &str) -> Result<Option<String>, String> {
        self.asked.send(()).unwrap();
        if self.allowed.lock().unwrap().recv().unwrap() { Ok(Some("7".into())) } else { Err("refused".into()) }
    }

    fn write(&self, _: &str, _: Option<&str>) -> Result<(), String> {
        Ok(())
    }
}

#[test]
fn unlocking_waits_for_the_user_and_can_be_tried_again() {
    let server = Server::start();
    let ((asked, asking), (allow, allowed)) = (mpsc::channel(), mpsc::channel());
    let session = AuthSession::new(&server.origin, "a", Box::new(Asking { asked, allowed: Mutex::new(allowed) }));
    for answer in [false, true] {
        thread::scope(|scope| {
            let unlocked = scope.spawn(|| session.unlock());
            asking.recv().unwrap();
            assert!(session.storing());
            allow.send(answer).unwrap();
            assert_eq!(unlocked.join().unwrap().is_ok(), answer);
        });
        assert!(!session.storing());
    }
    // Nothing was sent, and a request after it does not ask again.
    assert!(server.cookies().is_empty());
    post(&session, "/api/v1/auth/me").unwrap();
    assert_eq!(server.cookies(), [Some("lumilio_refresh=7".into())]);
    assert!(asking.try_recv().is_err());
}

/// Runs itself again with a proxy in its environment, which a process reads
/// once: a proxy is no way to this computer's own Server.
#[test]
fn a_proxy_is_not_asked_for_this_computer() {
    let server = Server::start();
    if std::env::var_os("LUMILIO_TEST_PROXIED").is_some() {
        assert_eq!(post(&open(&server.origin, &Disk::default()), "/api/v1/auth/login").unwrap(), 200);
        assert_eq!(server.cookies().len(), 1);
        return;
    }
    let status = std::process::Command::new(std::env::current_exe().unwrap())
        .args(["--exact", "a_proxy_is_not_asked_for_this_computer"])
        .envs(["http_proxy", "https_proxy", "all_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"].map(|name| (name, "http://127.0.0.1:1")))
        .env_remove("NO_PROXY")
        .env_remove("no_proxy")
        .env("LUMILIO_TEST_PROXIED", "1")
        .status()
        .unwrap();
    assert!(status.success());
}
