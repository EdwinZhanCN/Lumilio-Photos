//! The server's host interface (`/internal/v1`, server/README.md): what only
//! the app that started the server may ask it. The server answers it on
//! loopback to whoever has the token it read from its standard input.
use serde::{Deserialize, Serialize, de::DeserializeOwned};
use std::{collections::BTreeMap, fmt, net::Ipv4Addr, sync::Arc, time::Duration};
use ureq::{
    Agent, Body,
    http::{Response, StatusCode, header},
};

/// Longer than the server holds a question whose answer has not changed (25 s).
const PATIENCE: Duration = Duration::from_secs(40);
/// For a question the server answers at once.
const ANSWER: Duration = Duration::from_secs(10);
const TOKEN_BYTES: usize = 32;

/// What the server knows its app by. New at every start and in no file.
#[derive(Clone)]
pub(crate) struct Token(Arc<str>);

impl Token {
    pub(crate) fn new() -> Result<Self, getrandom::Error> {
        let mut bytes = [0; TOKEN_BYTES];
        getrandom::getrandom(&mut bytes)?;
        Ok(Self(bytes.iter().map(|byte| format!("{byte:02x}")).collect::<String>().into()))
    }

    /// As the server reads it: one line.
    pub(crate) fn line(&self) -> String {
        format!("{}\n", self.0)
    }
}

/// Someone asks for a folder on this computer.
#[derive(Clone, Debug, PartialEq, Deserialize)]
pub struct FolderTask {
    pub id: String,
    /// The key its requester made it under.
    pub request_id: String,
    /// Proves that the answer is to this task as it was shown.
    pub nonce: String,
    /// `authorize_storage_location`, `open_repository`,
    /// `locate_storage_location` or `locate_repository`.
    pub kind: String,
    /// Who asks; empty when the account is gone.
    pub actor: String,
    /// What the requester calls the new Storage Location; empty when nothing.
    pub name: String,
    /// The Storage Location or Repository to find again; empty for the others.
    pub target: String,
}

/// The tasks that wait for a folder, oldest first.
#[derive(Clone, Debug, PartialEq, Deserialize)]
pub struct FolderTasks {
    /// Changes whenever the tasks do.
    pub version: u64,
    pub tasks: Vec<FolderTask>,
}

/// A Lumi node this computer found with mDNS.
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct LumiNode {
    /// What the node calls itself.
    pub name: String,
    /// `host:port`.
    pub address: String,
    /// What it says of itself.
    pub txt: BTreeMap<String, String>,
}

#[derive(Debug)]
pub enum HostError {
    /// There is no answer, or not one this version reads; why.
    Failed(String),
    /// The server refused.
    Refused(u16),
}

impl std::error::Error for HostError {}

impl fmt::Display for HostError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Failed(why) => f.write_str(why),
            Self::Refused(status) => write!(f, "the server refused: {status}"),
        }
    }
}

fn failed(error: impl fmt::Display) -> HostError {
    HostError::Failed(error.to_string())
}

/// A running server's host interface.
#[derive(Clone)]
pub struct Host {
    base: String,
    token: Token,
    agent: Agent,
}

impl Host {
    pub(crate) fn new(port: u16, token: Token) -> Self {
        let agent = Agent::config_builder()
            // A proxy from the environment cannot reach this computer, and
            // must not see the token.
            .proxy(None)
            .max_redirects(0)
            .max_redirects_will_error(false)
            .http_status_as_error(false)
            .build()
            .into();
        Self { base: format!("http://{}:{port}/internal/v1", Ipv4Addr::LOCALHOST), token, agent }
    }

    /// The tasks that wait for a folder. At once without `after`; with the
    /// version they were last read at, once they have changed, or the same
    /// again after a while. `None` when the server is stopping.
    pub fn tasks(&self, after: Option<u64>) -> Result<Option<FolderTasks>, HostError> {
        let mut request = self.agent.get(format!("{}/storage/tasks", self.base)).header(header::AUTHORIZATION, self.bearer());
        if let Some(version) = after {
            request = request.query("after", version.to_string());
        }
        let response = request.config().timeout_global(Some(PATIENCE)).build().call().map_err(failed)?;
        if response.status() == StatusCode::NO_CONTENT {
            return Ok(None);
        }
        read(response).map(Some)
    }

    /// Runs the task on the folder picked for it. Resolves with how the task
    /// stands then, which its requester reads too. It takes as long as the
    /// folder does.
    pub fn approve(&self, task: &str, nonce: &str, folder: &str) -> Result<String, HostError> {
        #[derive(Serialize)]
        struct Execute<'a> {
            nonce: &'a str,
            path: &'a str,
        }
        self.settle(task, "execute", &serde_json::to_string(&Execute { nonce, path: folder }).map_err(failed)?)
    }

    /// Whether the server works: it indexes, say, or is sent files.
    pub fn working(&self) -> Result<bool, HostError> {
        #[derive(Deserialize)]
        struct Activity {
            working: bool,
        }
        let request = self.agent.get(format!("{}/activity", self.base)).header(header::AUTHORIZATION, self.bearer());
        let response = request.config().timeout_global(Some(ANSWER)).build().call().map_err(failed)?;
        read::<Activity>(response).map(|activity| activity.working)
    }

    /// Nobody picks a folder for the task.
    pub fn decline(&self, task: &str) -> Result<(), HostError> {
        self.settle(task, "cancel", "{}").map(drop)
    }

    fn settle(&self, task: &str, how: &str, body: &str) -> Result<String, HostError> {
        #[derive(Deserialize)]
        struct Outcome {
            status: String,
        }
        // An id from the server; checked because it goes into a path.
        if !task.bytes().all(|byte| byte.is_ascii_alphanumeric() || byte == b'-') {
            return Err(failed(format!("{task}: not a task")));
        }
        let response = self
            .agent
            .post(format!("{}/storage/tasks/{task}/{how}", self.base))
            .header(header::AUTHORIZATION, self.bearer())
            .header(header::CONTENT_TYPE, "application/json")
            .send(body)
            .map_err(failed)?;
        read::<Outcome>(response).map(|outcome| outcome.status)
    }

    /// Tells the server every Lumi node there is. Only of a server whose
    /// [`Config::external_mdns`](crate::Config::external_mdns) is set.
    pub fn lumi_nodes(&self, nodes: &[LumiNode]) -> Result<(), HostError> {
        #[derive(Serialize)]
        struct Nodes<'a> {
            nodes: &'a [LumiNode],
        }
        let response = self
            .agent
            .put(format!("{}/lumi/nodes", self.base))
            .header(header::AUTHORIZATION, self.bearer())
            .header(header::CONTENT_TYPE, "application/json")
            .config()
            .timeout_global(Some(PATIENCE))
            .build()
            .send(&serde_json::to_string(&Nodes { nodes }).map_err(failed)?)
            .map_err(failed)?;
        if response.status().is_success() { Ok(()) } else { Err(HostError::Refused(response.status().as_u16())) }
    }

    fn bearer(&self) -> String {
        format!("Bearer {}", self.token.0)
    }
}

fn read<T: DeserializeOwned>(mut response: Response<Body>) -> Result<T, HostError> {
    if !response.status().is_success() {
        return Err(HostError::Refused(response.status().as_u16()));
    }
    let body = response.body_mut().read_to_string().map_err(failed)?;
    serde_json::from_str(&body).map_err(failed)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::{
        io::{BufRead, BufReader, Read, Write},
        net::TcpListener,
        thread::JoinHandle,
    };

    const TASKS: &str = r#"{"version":1767225600000001,"tasks":[{"id":"t-1","request_id":"r-1","nonce":"n-1","kind":"locate_repository","actor":"Ann","name":"","target":"Family","expires_at":"2099-01-01T00:00:00Z"}]}"#;

    /// A server that gives one answer, and what it was asked.
    fn answering(status: &str, body: &str) -> (Host, JoinHandle<(String, String)>) {
        let listener = TcpListener::bind((Ipv4Addr::LOCALHOST, 0)).unwrap();
        let port = listener.local_addr().unwrap().port();
        let answer = format!("HTTP/1.1 {status}\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{body}", body.len());
        let asked = std::thread::spawn(move || {
            let (stream, _) = listener.accept().unwrap();
            let mut stream = BufReader::new(stream);
            let mut head = String::new();
            while !head.ends_with("\r\n\r\n") {
                stream.read_line(&mut head).unwrap();
            }
            let length = head.to_ascii_lowercase().split("content-length: ").nth(1).map_or(0, |rest| rest.lines().next().unwrap().parse().unwrap());
            let mut body = vec![0; length];
            stream.read_exact(&mut body).unwrap();
            stream.get_mut().write_all(answer.as_bytes()).unwrap();
            (head, String::from_utf8(body).unwrap())
        });
        (Host::new(port, Token("secret".into())), asked)
    }

    #[test]
    fn a_token_is_one_line_the_server_takes_and_never_the_same() {
        let (one, other) = (Token::new().unwrap().line(), Token::new().unwrap().line());
        assert_eq!(one.len(), 2 * TOKEN_BYTES + 1);
        assert!(one.trim_end().bytes().all(|byte| byte.is_ascii_hexdigit()) && one.ends_with('\n'));
        assert_ne!(one, other);
    }

    #[test]
    fn tasks_are_read_after_a_version() {
        let (host, asked) = answering("200 OK", TASKS);
        let found = host.tasks(Some(7)).unwrap().unwrap();
        assert_eq!(found.version, 1_767_225_600_000_001);
        assert_eq!(found.tasks[0].target, "Family");
        let (head, _) = asked.join().unwrap();
        assert!(head.starts_with("GET /internal/v1/storage/tasks?after=7 HTTP/1.1"), "{head}");
        assert!(head.to_ascii_lowercase().contains("authorization: bearer secret"), "{head}");
    }

    #[test]
    fn a_stopping_server_has_no_tasks() {
        let (host, _asked) = answering("204 No Content", "");
        assert_eq!(host.tasks(None).unwrap(), None);
    }

    #[test]
    fn the_folder_goes_with_the_nonce() {
        let (host, asked) = answering("200 OK", r#"{"status":"succeeded"}"#);
        assert_eq!(host.approve("t-1", "n-1", "/Volumes/a \"b\"").unwrap(), "succeeded");
        let (head, body) = asked.join().unwrap();
        assert!(head.starts_with("POST /internal/v1/storage/tasks/t-1/execute HTTP/1.1"), "{head}");
        assert_eq!(body, r#"{"nonce":"n-1","path":"/Volumes/a \"b\""}"#);
    }

    #[test]
    fn whether_it_works_is_asked_with_the_token() {
        let (host, asked) = answering("200 OK", r#"{"working":true}"#);
        assert!(host.working().unwrap());
        let (head, _) = asked.join().unwrap();
        assert!(head.starts_with("GET /internal/v1/activity HTTP/1.1"), "{head}");
        assert!(head.to_ascii_lowercase().contains("authorization: bearer secret"), "{head}");
    }

    #[test]
    fn every_lumi_node_goes_at_once() {
        let (host, asked) = answering("204 No Content", "");
        let node = LumiNode { name: "attic".into(), address: "192.168.1.9:50051".into(), txt: [("v".into(), "2".into())].into() };
        host.lumi_nodes(&[node]).unwrap();
        let (head, body) = asked.join().unwrap();
        assert!(head.starts_with("PUT /internal/v1/lumi/nodes HTTP/1.1"), "{head}");
        assert_eq!(body, r#"{"nodes":[{"name":"attic","address":"192.168.1.9:50051","txt":{"v":"2"}}]}"#);
        let (host, _asked) = answering("404 Not Found", "{}");
        assert!(matches!(host.lumi_nodes(&[]), Err(HostError::Refused(404))));
    }

    #[test]
    fn a_refusal_is_told_apart() {
        let (host, _asked) = answering("409 Conflict", "{}");
        assert!(matches!(host.decline("t-1"), Err(HostError::Refused(409))));
    }

    #[test]
    fn only_an_id_goes_into_the_path() {
        let host = Host::new(1, Token("secret".into()));
        assert!(matches!(host.decline("../x"), Err(HostError::Failed(why)) if why.contains("not a task")));
    }
}
