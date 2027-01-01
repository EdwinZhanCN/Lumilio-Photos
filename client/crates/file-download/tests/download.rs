use file_download::{Download, Error, Place, Request, safe_name, write};
use std::{
    fs,
    io::{Read, Write},
    net::{TcpListener, TcpStream},
    path::{Path, PathBuf},
    sync::{
        Arc,
        atomic::{AtomicU32, Ordering},
        mpsc::{Receiver, channel},
    },
    thread,
    time::{Duration, Instant},
};

/// A folder of the test's own, gone with it.
struct Dir(PathBuf);

impl Dir {
    fn new() -> Self {
        static NEXT: AtomicU32 = AtomicU32::new(0);
        let dir = std::env::temp_dir().join(format!("file-download-{}-{}", std::process::id(), NEXT.fetch_add(1, Ordering::Relaxed)));
        fs::create_dir(&dir).unwrap();
        Self(dir)
    }

    fn names(&self) -> Vec<String> {
        let mut names: Vec<_> = fs::read_dir(&self.0).unwrap().map(|entry| entry.unwrap().file_name().into_string().unwrap()).collect();
        names.sort();
        names
    }
}

impl Drop for Dir {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

/// Reads one request: its head, and its body of the length it says.
fn read_request(stream: &mut TcpStream) -> (String, String) {
    let mut bytes = vec![];
    let mut buffer = [0; 4096];
    loop {
        if let Some(end) = bytes.windows(4).position(|window| window == b"\r\n\r\n") {
            let head = String::from_utf8(bytes[..end].to_vec()).unwrap();
            let length = head.lines().find_map(|line| line.to_ascii_lowercase().strip_prefix("content-length: ")?.parse().ok()).unwrap_or(0);
            if bytes.len() >= end + 4 + length {
                return (head, String::from_utf8(bytes[end + 4..].to_vec()).unwrap());
            }
        }
        let read = stream.read(&mut buffer).unwrap();
        assert!(read > 0, "the request ended early");
        bytes.extend_from_slice(&buffer[..read]);
    }
}

/// A Server for one request, which `answer` answers; its address, and the
/// request.
fn serve(answer: impl FnOnce(&mut TcpStream) + Send + 'static) -> (String, Receiver<(String, String)>) {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let url = format!("http://{}/file", listener.local_addr().unwrap());
    let (got, requests) = channel();
    thread::spawn(move || {
        let mut stream = listener.accept().unwrap().0;
        got.send(read_request(&mut stream)).unwrap();
        answer(&mut stream);
    });
    (url, requests)
}

fn at(path: &Path) -> Place {
    Place::File(path.to_owned())
}

fn get(url: String) -> Request {
    Request { url, ..Request::default() }
}

fn wait_for(what: impl Fn() -> bool) {
    let start = Instant::now();
    while !what() {
        assert!(start.elapsed() < Duration::from_secs(20), "waited too long");
        thread::yield_now();
    }
}

#[test]
fn a_file_is_saved_over_the_one_the_user_chose() {
    let dir = Dir::new();
    let path = dir.0.join("备份.sqlite3");
    fs::write(&path, "older and longer").unwrap();
    let (url, requests) = serve(|stream| stream.write_all(b"HTTP/1.1 200 OK\r\nContent-Length: 5\r\n\r\nbytes").unwrap());
    let download = Download::default();
    download.save(&Request { headers: vec![("Authorization".into(), "Bearer t".into())], ..get(url) }, &at(&path)).unwrap();
    assert_eq!(fs::read(&path).unwrap(), b"bytes");
    assert_eq!(dir.names(), ["备份.sqlite3"]);
    assert_eq!(download.progress(), (5, 5));
    let (head, _) = requests.recv().unwrap();
    assert!(head.starts_with("GET /file HTTP/1.1\r\n"));
    assert!(head.to_ascii_lowercase().contains("authorization: bearer t"));
}

#[test]
fn a_body_is_posted_and_an_archive_of_unknown_length_saved() {
    let dir = Dir::new();
    let path = dir.0.join("assets.zip");
    let (url, requests) = serve(|stream| stream.write_all(b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n3\r\nabc\r\n2\r\nde\r\n0\r\n\r\n").unwrap());
    let download = Download::default();
    let headers = vec![("Content-Type".into(), "application/json".into())];
    download.save(&Request { headers, body: Some("{\"asset_ids\":[]}".into()), ..get(url) }, &at(&path)).unwrap();
    assert_eq!(fs::read(&path).unwrap(), b"abcde");
    assert_eq!(download.progress(), (5, 0));
    let (head, body) = requests.recv().unwrap();
    assert!(head.starts_with("POST /file HTTP/1.1\r\n"));
    assert!(head.to_ascii_lowercase().contains("content-type: application/json"));
    assert_eq!(body, "{\"asset_ids\":[]}");
}

#[test]
fn a_refusal_and_an_answer_cut_short_leave_what_was_there() {
    let dir = Dir::new();
    let path = dir.0.join("film.mov");
    fs::write(&path, "older").unwrap();
    let (url, _requests) = serve(|stream| stream.write_all(b"HTTP/1.1 401 Unauthorized\r\nContent-Length: 2\r\n\r\n{}").unwrap());
    assert!(matches!(Download::default().save(&get(url), &at(&path)), Err(Error::Refused(401))));
    for short in ["Content-Length: 9\r\n\r\nabc", "Transfer-Encoding: chunked\r\n\r\n3\r\nabc\r\n"] {
        let (url, _requests) = serve(move |stream| stream.write_all(format!("HTTP/1.1 200 OK\r\n{short}").as_bytes()).unwrap());
        assert!(matches!(Download::default().save(&get(url), &at(&path)), Err(Error::Failed(_))), "{short:?}");
    }
    assert_eq!(fs::read(&path).unwrap(), b"older");
    assert_eq!(dir.names(), ["film.mov"]);
}

#[test]
fn until_all_has_come_a_part_is_beside_the_file_and_an_abort_removes_it() {
    let dir = Dir::new();
    let path = dir.0.join("film.mov");
    let (release, held) = channel::<()>();
    let (url, _requests) = serve(move |stream| {
        stream.write_all(b"HTTP/1.1 200 OK\r\nContent-Length: 9\r\n\r\nabc").unwrap();
        let _ = held.recv();
    });
    let download = Arc::new(Download::default());
    let saving = thread::spawn({
        let (download, path) = (download.clone(), path.clone());
        move || download.save(&get(url), &at(&path))
    });
    wait_for(|| download.progress() == (3, 9));
    let names = dir.names();
    assert!(matches!(&names[..], [part] if part.ends_with(".part")), "{names:?}");
    // The Server sends nothing more, and does not hang up.
    download.abort();
    wait_for(|| download.is_gone());
    assert_eq!(dir.names(), [""; 0]);
    assert!(matches!(saving.join().unwrap(), Err(Error::Aborted)));
    drop(release);
}

#[test]
fn a_download_aborted_before_it_starts_asks_nothing() {
    let dir = Dir::new();
    let download = Download::default();
    download.abort();
    assert!(matches!(download.save(&get("http://127.0.0.1:1/".into()), &at(&dir.0.join("a"))), Err(Error::Aborted)));
    assert_eq!(dir.names(), [""; 0]);
}

#[test]
fn a_folder_that_is_not_there_fails_with_its_path() {
    let dir = Dir::new();
    let path = dir.0.join("gone").join("codes.txt");
    let error = write(&path, "codes").unwrap_err();
    assert!(error.to_string().starts_with(&path.display().to_string()), "{error}");
}

#[test]
fn text_is_written_whole() {
    let dir = Dir::new();
    let path = dir.0.join("codes.txt");
    fs::write(&path, "older and longer").unwrap();
    write(&path, "恢复码\n").unwrap();
    assert_eq!(fs::read_to_string(&path).unwrap(), "恢复码\n");
    assert_eq!(dir.names(), ["codes.txt"]);
}

#[test]
fn a_file_for_a_folder_takes_no_name_that_is_taken_when_it_arrives() {
    let dir = Dir::new();
    let save = |name: &str, meanwhile: &[&str]| {
        let (release, held) = channel::<()>();
        let (url, requests) = serve(move |stream| {
            let _ = held.recv();
            stream.write_all(b"HTTP/1.1 200 OK\r\nContent-Length: 3\r\n\r\nnew").unwrap();
        });
        let place = Place::Folder { folder: dir.0.clone(), name: name.into() };
        let saving = thread::spawn(move || Download::default().save(&get(url), &place));
        requests.recv().unwrap();
        for taken in meanwhile {
            fs::write(dir.0.join(taken), "old").unwrap();
        }
        release.send(()).unwrap();
        let path = saving.join().unwrap().unwrap();
        assert_eq!(fs::read(&path).unwrap(), b"new");
        assert_eq!(path.parent(), Some(dir.0.as_path()));
        path.file_name().unwrap().to_str().unwrap().to_owned()
    };
    assert_eq!(save("a.b.jpg", &[]), "a.b.jpg");
    assert_eq!(save("a.b.jpg", &["a.b (2).jpg"]), "a.b (3).jpg");
    assert_eq!(save("README", &["README"]), "README (2)");
    assert_eq!(save(".hidden", &[".hidden"]), ".hidden (2)");
    assert_eq!(save("../../up.jpg", &[]), ".._.._up.jpg");
    for old in ["a.b (2).jpg", "README", ".hidden"] {
        assert_eq!(fs::read(dir.0.join(old)).unwrap(), b"old");
    }
    assert_eq!(dir.names().len(), 8, "{:?}", dir.names());
}

#[test]
fn a_safe_name_is_one_file_on_every_desktop() {
    for (name, safe) in [("../../etc/passwd", ".._.._etc_passwd"), ("..", "download"), ("", "download"), ("C:\\a?.jpg\n", "C__a_.jpg_"), ("a. .", "a"), ("海 (1).jpg", "海 (1).jpg")] {
        assert_eq!(safe_name(name), safe, "{name:?}");
    }
}

/// Runs itself again with a proxy in its environment, which a process reads
/// once: a proxy is no way to this computer's own Server.
#[test]
fn a_proxy_is_not_asked_for_this_computer() {
    if std::env::var_os("LUMILIO_TEST_PROXIED").is_some() {
        let dir = Dir::new();
        let (url, _requests) = serve(|stream| stream.write_all(b"HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok").unwrap());
        Download::default().save(&get(url), &at(&dir.0.join("a"))).unwrap();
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

#[test]
fn a_download_with_no_place_to_go_hangs_up() {
    let dir = Dir::new();
    let (closed, hung_up) = channel();
    let (url, _requests) = serve(move |stream| {
        stream.write_all(b"HTTP/1.1 200 OK\r\nContent-Length: 9\r\n\r\nabc").unwrap();
        let _ = stream.read(&mut [0; 1]);
        closed.send(()).unwrap();
    });
    let saved = Download::default().save(&get(url), &at(&dir.0.join("gone").join("film.mov")));
    assert!(matches!(saved, Err(Error::Disk { .. })));
    hung_up.recv_timeout(Duration::from_secs(10)).unwrap();
}
