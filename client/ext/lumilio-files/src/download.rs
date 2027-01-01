//! Saving files of the Server's on this computer: where, and the download.
use crate::{follow, text};
use file_download::{Download, Error, Place, Request};
use nsh_core::{
    element::pick_paths,
    file_dialog::{OpenDialog, SaveDialog},
    prelude::*,
};
use std::{
    collections::BTreeMap,
    path::{Path, PathBuf},
    sync::Arc,
};

/// What became of a download.
#[derive(Clone, Debug, Default, PartialEq, JsObject)]
pub struct DownloadAnswer {
    /// Where the file is.
    pub path: Option<String>,
    /// The status the Server refused it with; there is no file then.
    pub refused: Option<u32>,
}

/// Downloads to this computer.
#[module]
pub struct Downloads;

#[module]
impl Downloads {
    /// Asks where to save a file, suggesting `name`. None when the user
    /// chooses no place.
    pub async fn choose_file(name: String) -> Result<Option<String>, String> {
        pick_save_path(SaveDialog::new().file_name(file_download::safe_name(&name))).await?.map(path_text).transpose()
    }

    /// Asks for the folder several files go to. None when the user chooses
    /// none.
    pub async fn choose_folder() -> Result<Option<String>, String> {
        let chosen = pick_paths(OpenDialog::folders()).await?;
        chosen.and_then(|paths| paths.into_iter().next()).map(path_text).transpose()
    }

    /// Saves what the Server answers to a POST of `body`, or to a GET without
    /// one: at `path`, or with `name`, in the folder at `path` under that name
    /// or another when it is taken. `progress` hears the bytes saved and how
    /// many there are, 0 while nobody knows.
    pub async fn save(
        download: Instance<FileDownload>,
        url: String,
        headers: BTreeMap<String, String>,
        body: Option<String>,
        path: String,
        name: Option<String>,
        #[args(saved, total)] progress: Callback<(f64, f64)>,
    ) -> Result<DownloadAnswer, String> {
        let download = download.with(|download| download.0.clone());
        let request = Request { url, headers: headers.into_iter().collect(), body };
        let place = match name {
            Some(name) => Place::Folder { folder: path.into(), name },
            None => Place::File(path.into()),
        };
        let saving = blocking({
            let download = download.clone();
            move || download.save(&request, &place)
        });
        match follow(saving, || download.progress(), || download.is_gone(), &progress).await? {
            Some(Ok(path)) => Ok(DownloadAnswer { path: Some(path_text(path)?), refused: None }),
            Some(Err(Error::Refused(status))) => Ok(DownloadAnswer { path: None, refused: Some(status.into()) }),
            Some(Err(error)) => Err(text(error)),
            None => Err(text(Error::Aborted)),
        }
    }

    /// Writes `content` at `path`.
    pub async fn write(path: String, content: String) -> Result<(), String> {
        blocking(move || file_download::write(Path::new(&path), &content)).await.map_err(text)?.map_err(text)
    }

    /// Shows the file at `path` in the system's file manager.
    pub async fn show(path: String) -> Result<(), String> {
        reveal_path(path).await
    }
}

fn path_text(path: PathBuf) -> Result<String, String> {
    path.into_os_string().into_string().map_err(|path| format!("{}: not a name in Unicode", path.display()))
}

/// One file being saved.
#[class]
#[derive(Default)]
pub struct FileDownload(Arc<Download>);

#[class]
impl FileDownload {
    /// A download not started yet.
    pub fn new() -> Self {
        Self::default()
    }

    /// Ends the download, or keeps it from starting; `Downloads.save` rejects.
    pub fn abort(&self) {
        self.0.abort();
    }
}
