//! Files on this computer for the desktop apps: the dialogs that choose them,
//! what is dropped on the window, their hashes, sending them to the Server, and
//! saving what the Server has. The app holds paths, never contents. On the web
//! the host does this with the browser's `File`s and downloads.
mod download;

use download::{Downloads, FileDownload};
use file_upload::{Error, File, Form, Part, Version};
use nsh_core::{
    element::pick_paths,
    file_dialog::{FileFilter, OpenDialog},
    prelude::*,
};
use std::{
    collections::BTreeMap,
    path::{Path, PathBuf},
    sync::Arc,
    time::Duration,
};
use url::Url;

#[native_module("lumilio-files")]
fn native(registry: &mut Registry) {
    registry.class::<FormUpload>().class::<FileDownload>().module::<Files>().module::<Downloads>();
}

/// A file the user gave.
#[derive(Clone, Debug, PartialEq, JsObject)]
pub struct LocalFile {
    /// Where it is.
    pub path: String,
    /// Its name.
    pub name: String,
    /// From the folder it was given in, that folder's name first; its name
    /// for a file given itself.
    pub relative_path: String,
    /// In bytes.
    pub size: f64,
    /// When it was last written, in milliseconds since the epoch.
    pub modified: f64,
}

/// A file's content hash and what the file was when it was read.
#[derive(Clone, Debug, PartialEq, JsObject)]
pub struct FileHash {
    /// BLAKE3, as hex.
    pub hash: String,
    /// In bytes.
    pub size: f64,
    /// When it was last written, in milliseconds since the epoch.
    pub modified: f64,
}

/// A file, or a byte range of one, in a form.
#[derive(Clone, Debug, PartialEq, JsObject)]
pub struct FilePart {
    /// The form field.
    pub name: String,
    /// The file.
    pub path: String,
    /// What the form calls it.
    pub filename: String,
    /// Where the range starts: 0 without.
    pub start: Option<f64>,
    /// Where it ends: the file's end without.
    pub end: Option<f64>,
    /// The file's size when it was read last.
    pub size: f64,
    /// When it had last been written then.
    pub modified: f64,
}

/// Files on this computer.
#[module]
pub struct Files;

#[module]
impl Files {
    /// Asks for files with one of `extensions` (any without), which the dialog
    /// calls `kind` where it names them. None when the user chooses none.
    pub async fn choose(extensions: Vec<String>, kind: String) -> Result<Vec<LocalFile>, String> {
        let dialog = OpenDialog::files().multiple(true);
        ask(if extensions.is_empty() { dialog } else { dialog.filter(FileFilter::new(kind, extensions)) }).await
    }

    /// Asks for folders; the files in them and in the folders inside.
    pub async fn choose_folder() -> Result<Vec<LocalFile>, String> {
        ask(OpenDialog::folders().multiple(true)).await
    }

    /// The files at `file:` URLs, as a drop names them, and in the folders
    /// among them.
    pub async fn at(urls: Vec<String>) -> Result<Vec<LocalFile>, String> {
        let path = |url: String| Url::parse(&url).ok().and_then(|parsed| parsed.to_file_path().ok()).ok_or_else(|| format!("{url}: not a file on this computer"));
        find(urls.into_iter().map(path).collect::<Result<_, _>>()?).await
    }

    /// The files at `paths`, as the system opens the app with them, and in the
    /// folders among them.
    pub async fn open(paths: Vec<String>) -> Result<Vec<LocalFile>, String> {
        find(paths.into_iter().map(PathBuf::from).collect()).await
    }

    /// Hashes the file at `path`.
    pub async fn hash(path: String) -> Result<FileHash, String> {
        let file_upload::Hashed { hash, version } = blocking(move || file_upload::hash(Path::new(&path))).await.map_err(text)?.map_err(text)?;
        Ok(FileHash { hash, size: version.size as f64, modified: version.modified })
    }

    /// Sends `upload`: posts text `fields`, then `parts`, to `url`; `progress`
    /// hears the bytes sent and how many there are. Resolves with the status
    /// and the body of the answer, whatever it is.
    pub async fn send(
        upload: Instance<FormUpload>,
        url: String,
        headers: BTreeMap<String, String>,
        fields: BTreeMap<String, String>,
        parts: Vec<FilePart>,
        #[args(sent, total)] progress: Callback<(f64, f64)>,
    ) -> Result<FormAnswer, String> {
        let upload = upload.with(|upload| upload.0.clone());
        let form = Form { url, headers: headers.into_iter().collect(), fields: fields.into_iter().collect(), parts: parts.into_iter().map(part).collect() };
        let sending = blocking({
            let upload = upload.clone();
            move || upload.send(form)
        });
        match follow(sending, || upload.progress(), || upload.is_aborted(), &progress).await? {
            Some(answer) => answer.map(|answer| FormAnswer { status: answer.status.into(), body: answer.body }).map_err(text),
            None => Err(text(Error::Aborted)),
        }
    }
}

/// Waits for `work`, a transfer on a thread of its own, and tells `progress`
/// how far it is. None once it is `aborted` and need not be waited for.
async fn follow<T, E: std::fmt::Display>(
    work: impl Future<Output = Result<T, E>>,
    done: impl Fn() -> (u64, u64),
    aborted: impl Fn() -> bool,
    progress: &Callback<(f64, f64)>,
) -> Result<Option<T>, String> {
    let mut work = std::pin::pin!(work);
    let mut told = 0;
    loop {
        let result = tokio::select! {
            result = &mut work => Some(result),
            () = timer(PROGRESS) => None,
        };
        let (now, total) = done();
        if now != told {
            told = now;
            progress.post((now as f64, total as f64));
        }
        if let Some(result) = result {
            return result.map(Some).map_err(text);
        }
        if aborted() {
            return Ok(None);
        }
    }
}

async fn ask(dialog: OpenDialog) -> Result<Vec<LocalFile>, String> {
    match pick_paths(dialog).await? {
        Some(paths) => find(paths).await,
        None => Ok(vec![]),
    }
}

async fn find(paths: Vec<PathBuf>) -> Result<Vec<LocalFile>, String> {
    let found = blocking(move || file_upload::find(&paths)).await.map_err(text)?.map_err(text)?;
    found.into_iter().map(local).collect()
}

fn local(file: File) -> Result<LocalFile, String> {
    let path = file.path.into_os_string().into_string().map_err(|path| format!("{}: not a name in Unicode", path.display()))?;
    Ok(LocalFile { path, name: file.name, relative_path: file.relative, size: file.version.size as f64, modified: file.version.modified })
}

fn text(error: impl std::fmt::Display) -> String {
    error.to_string()
}

/// How often a transfer under way tells how far it is.
const PROGRESS: Duration = Duration::from_millis(100);

/// One multipart form sent to the Server.
#[class]
#[derive(Default)]
pub struct FormUpload(Arc<file_upload::Upload>);

#[class]
impl FormUpload {
    /// A form not sent yet.
    pub fn new() -> Self {
        Self::default()
    }

    /// Ends the request, or keeps it from starting; `Files.send` rejects.
    pub fn abort(&self) {
        self.0.abort();
    }
}

/// What the Server answered.
#[derive(Clone, Debug, PartialEq, JsObject)]
pub struct FormAnswer {
    /// The HTTP status.
    pub status: u32,
    /// The body, as text.
    pub body: String,
}

fn part(part: FilePart) -> Part {
    let range = match (part.start, part.end) {
        (None, None) => None,
        (start, end) => Some((start.unwrap_or(0.0) as u64, end.unwrap_or(part.size) as u64)),
    };
    Part { name: part.name, path: part.path.into(), filename: part.filename, range, version: Version { size: part.size as u64, modified: part.modified } }
}
