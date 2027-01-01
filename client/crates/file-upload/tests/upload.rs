use file_upload::{Answer, Error, File, Form, Part, Upload, find, hash};
use std::{
    fs,
    io::{Read, Write},
    net::{Shutdown, TcpListener, TcpStream},
    path::PathBuf,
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
        let dir = std::env::temp_dir().join(format!("file-upload-{}-{}", std::process::id(), NEXT.fetch_add(1, Ordering::Relaxed)));
        fs::create_dir(&dir).unwrap();
        Self(dir)
    }

    fn write(&self, name: &str, bytes: &[u8]) -> PathBuf {
        let path = self.0.join(name);
        fs::create_dir_all(path.parent().unwrap()).unwrap();
        fs::write(&path, bytes).unwrap();
        path
    }

    fn file(&self, name: &str, bytes: &[u8]) -> File {
        find(&[self.write(name, bytes)]).unwrap().remove(0)
    }
}

impl Drop for Dir {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

/// A request as it came: its head and its body.
struct Request {
    head: String,
    body: Vec<u8>,
    /// Which connection it came on, from 1.
    connection: u32,
}

/// Reads one request; `None` when the connection ends before it is whole.
fn read_request(stream: &mut TcpStream, connection: u32) -> Option<Request> {
    let mut bytes = vec![];
    let mut buffer = [0; 64 * 1024];
    loop {
        if let Some(end) = bytes.windows(4).position(|window| window == b"\r\n\r\n") {
            let head = String::from_utf8(bytes[..end].to_vec()).unwrap();
            let length: usize = head.lines().find_map(|line| line.to_ascii_lowercase().strip_prefix("content-length: ")?.parse().ok()).unwrap();
            if bytes.len() >= end + 4 + length {
                return Some(Request { head, body: bytes[end + 4..].to_vec(), connection });
            }
        }
        match stream.read(&mut buffer) {
            Ok(read) if read > 0 => bytes.extend_from_slice(&buffer[..read]),
            _ => return None,
        }
    }
}

/// A Server that answers every request with `answer`, on each connection as
/// long as it lasts. Its address, and the requests it got.
fn serve(answer: &'static str) -> (String, Receiver<Request>) {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let url = format!("http://{}/upload", listener.local_addr().unwrap());
    let (got, requests) = channel();
    thread::spawn(move || {
        for (stream, connection) in listener.incoming().zip(1..) {
            let got = got.clone();
            let mut stream = stream.unwrap();
            thread::spawn(move || {
                while let Some(request) = read_request(&mut stream, connection) {
                    if got.send(request).is_err() || stream.write_all(answer.as_bytes()).is_err() {
                        break;
                    }
                }
            });
        }
    });
    (url, requests)
}

const OK: &str = "HTTP/1.1 200 OK\r\nContent-Length: 11\r\n\r\n{\"ok\":true}";

fn part(file: &File, name: &str, range: Option<(u64, u64)>) -> Part {
    Part { name: name.into(), path: file.path.clone(), filename: file.name.clone(), range, version: file.version }
}

/// The body with its boundary, which differs every time, as `B`.
fn plain(request: &Request) -> String {
    let boundary = request.head.lines().find_map(|line| line.split_once("boundary=")).unwrap().1;
    String::from_utf8(request.body.clone()).unwrap().replace(boundary, "B")
}

#[test]
fn a_form_goes_as_browsers_send_it() {
    let dir = Dir::new();
    let (url, requests) = serve(OK);
    // Windows allows no such name on its own disks, but a share can hold one.
    let quoted = File { name: "海 \"a\".jpg".into(), ..dir.file("a.jpg", b"first") };
    let form = Form {
        url,
        headers: vec![("Authorization".into(), "Bearer t".into())],
        fields: vec![("repository_id".into(), "r1".into())],
        parts: vec![part(&quoted, "single_1", None), part(&dir.file("b.mov", b"0123456789"), "chunk_2_1_3", Some((4, 8)))],
    };
    let upload = Upload::default();
    assert_eq!(upload.send(form).unwrap(), Answer { status: 200, body: "{\"ok\":true}".into() });
    let request = requests.recv().unwrap();
    assert!(request.head.starts_with("POST /upload HTTP/1.1\r\n"));
    assert!(request.head.to_ascii_lowercase().contains("authorization: bearer t"));
    assert!(!request.head.to_ascii_lowercase().contains("transfer-encoding"));
    assert_eq!(
        plain(&request),
        "--B\r\nContent-Disposition: form-data; name=\"repository_id\"\r\n\r\nr1\r\n\
         --B\r\nContent-Disposition: form-data; name=\"single_1\"; filename=\"海 %22a%22.jpg\"\r\nContent-Type: application/octet-stream\r\n\r\nfirst\r\n\
         --B\r\nContent-Disposition: form-data; name=\"chunk_2_1_3\"; filename=\"b.mov\"\r\nContent-Type: application/octet-stream\r\n\r\n4567\r\n\
         --B--\r\n"
    );
    let length = request.body.len() as u64;
    assert_eq!(upload.progress(), (length, length));
}

#[test]
fn a_refusal_is_an_answer_and_a_redirect_is_not_followed() {
    let dir = Dir::new();
    let file = dir.file("a.jpg", b"a");
    let form = |url| Form { url, parts: vec![part(&file, "file", None)], ..Form::default() };
    let (refusing, _requests) = serve("HTTP/1.1 507 Insufficient Storage\r\nContent-Length: 4\r\n\r\nfull");
    assert_eq!(Upload::default().send(form(refusing)).unwrap(), Answer { status: 507, body: "full".into() });
    let (moved, requests) = serve("HTTP/1.1 302 Found\r\nLocation: /elsewhere\r\nContent-Length: 0\r\n\r\n");
    assert_eq!(Upload::default().send(form(moved)).unwrap().status, 302);
    assert_eq!(requests.try_iter().count(), 1);
}

#[test]
fn requests_after_one_another_share_a_connection() {
    let dir = Dir::new();
    let file = dir.file("a.jpg", b"a");
    let (url, requests) = serve(OK);
    // Other tests may take the agent between two of these, so not all share.
    for _ in 0..20 {
        Upload::default().send(Form { url: url.clone(), parts: vec![part(&file, "file", None)], ..Form::default() }).unwrap();
    }
    assert!(requests.try_iter().last().unwrap().connection < 20);
}

#[test]
fn a_file_that_changed_since_is_not_sent() {
    let dir = Dir::new();
    let (url, requests) = serve(OK);
    let file = dir.file("a.jpg", b"before");
    let form = Form { url: url.clone(), parts: vec![part(&file, "file", None)], ..Form::default() };
    dir.write("a.jpg", b"longer than before");
    let error = Upload::default().send(form.clone()).unwrap_err().to_string();
    assert!(error.contains("a.jpg") && error.contains("changed"), "{error}");
    fs::remove_file(&file.path).unwrap();
    let error = Upload::default().send(form).unwrap_err().to_string();
    assert!(error.contains("a.jpg"), "{error}");
    assert_eq!(requests.try_iter().count(), 0);
}

#[test]
fn abort_ends_a_request_the_server_does_not_read() {
    let dir = Dir::new();
    // More than the sockets' buffers hold.
    let file = dir.file("a.mov", &vec![7; 64 * 1024 * 1024]);
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let form = Form { url: format!("http://{}/", listener.local_addr().unwrap()), parts: vec![part(&file, "file", None)], ..Form::default() };
    let upload = Arc::new(Upload::default());
    let sending = thread::spawn({
        let upload = upload.clone();
        move || upload.send(form)
    });
    let (mut stream, _) = listener.accept().unwrap();
    // It has begun to send.
    stream.read_exact(&mut [0; 100]).unwrap();
    assert!(!upload.is_aborted());
    let asked = Instant::now();
    upload.abort();
    assert!(matches!(sending.join().unwrap(), Err(Error::Aborted)));
    assert!(asked.elapsed() < Duration::from_secs(5));
    let (sent, total) = upload.progress();
    assert!(sent < total, "{sent} of {total}");
    // What starts after it fails as well.
    assert!(matches!(upload.send(Form::default()), Err(Error::Aborted)));
}

#[test]
fn abort_ends_the_wait_for_an_answer() {
    let dir = Dir::new();
    let file = dir.file("a.jpg", b"a");
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let form = Form { url: format!("http://{}/", listener.local_addr().unwrap()), parts: vec![part(&file, "file", None)], ..Form::default() };
    let upload = Arc::new(Upload::default());
    let sending = thread::spawn({
        let upload = upload.clone();
        move || upload.send(form)
    });
    let (mut stream, _) = listener.accept().unwrap();
    assert!(read_request(&mut stream, 1).is_some());
    let asked = Instant::now();
    upload.abort();
    assert!(matches!(sending.join().unwrap(), Err(Error::Aborted)));
    assert!(asked.elapsed() < Duration::from_secs(5));
}

#[test]
fn a_connection_lost_on_the_way_fails() {
    let dir = Dir::new();
    let file = dir.file("a.mov", &vec![7; 64 * 1024 * 1024]);
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let form = Form { url: format!("http://{}/", listener.local_addr().unwrap()), parts: vec![part(&file, "file", None)], ..Form::default() };
    let sending = thread::spawn(move || Upload::default().send(form));
    let (mut stream, _) = listener.accept().unwrap();
    stream.read_exact(&mut [0; 100]).unwrap();
    stream.shutdown(Shutdown::Both).unwrap();
    drop(stream);
    assert!(matches!(sending.join().unwrap(), Err(Error::Failed(_))));
}

#[test]
fn a_folder_gives_its_files_in_order_with_their_place_in_it() {
    let dir = Dir::new();
    for name in ["Trip/b.jpg", "Trip/a.jpg", "Trip/2024/c.mov", "Trip/._a.jpg", "Trip/.hidden/d.jpg", "one.jpg"] {
        dir.write(name, name.as_bytes());
    }
    let found = find(&[dir.0.join("one.jpg"), dir.0.join("Trip")]).unwrap();
    let relative: Vec<_> = found.iter().map(|file| file.relative.as_str()).collect();
    assert_eq!(relative, ["one.jpg", "Trip/2024/c.mov", "Trip/a.jpg", "Trip/b.jpg"]);
    assert_eq!((found[1].name.as_str(), found[1].version.size), ("c.mov", 15));
    let missing = find(&[dir.0.join("gone.jpg")]).unwrap_err();
    assert_eq!(missing.path, dir.0.join("gone.jpg"));
}

#[cfg(unix)]
#[test]
fn links_in_a_folder_are_not_followed_and_one_given_itself_is() {
    use std::os::unix::fs::symlink;
    let dir = Dir::new();
    let real = dir.write("Real/a.jpg", b"a");
    fs::create_dir(dir.0.join("Trip")).unwrap();
    symlink(&real, dir.0.join("Trip/link.jpg")).unwrap();
    // Round in a circle.
    symlink(&dir.0, dir.0.join("Trip/up")).unwrap();
    assert_eq!(find(&[dir.0.join("Trip")]).unwrap(), []);
    let given = find(&[dir.0.join("Trip/link.jpg")]).unwrap();
    assert_eq!((given[0].name.as_str(), given[0].version.size), ("link.jpg", 1));
}

#[test]
fn a_hash_names_the_version_it_is_of() {
    let dir = Dir::new();
    let file = dir.file("abc", b"abc");
    let hashed = hash(&file.path).unwrap();
    // The reference implementation's.
    assert_eq!(hashed.hash, "6437b3ac38465133ffb63b75273a8db548c558465d79db03fd359c6cd5bd9d85");
    assert_eq!(hashed.version, file.version);
    assert!(hash(&dir.0.join("gone")).is_err());
}
