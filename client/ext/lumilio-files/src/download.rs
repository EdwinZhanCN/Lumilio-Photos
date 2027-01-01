//! Saving files of the Server's on this computer: where, and the download.
use crate::{follow, text};
use file_download::{Download, Error, Request};
use nsh_core::{element::pick_paths, file_dialog::OpenDialog, prelude::*};
use std::{
    collections::BTreeMap,
    path::{Path, PathBuf},
    sync::Arc,
};

/// Downloads to this computer.
#[module]
pub struct Downloads;

#[module]
impl Downloads {
    /// Asks for the folder several files go to. None when the user chooses
    /// none.
    pub async fn choose_folder() -> Result<Option<String>, String> {
        let chosen = pick_paths(OpenDialog::folders()).await?;
        chosen.and_then(|paths| paths.into_iter().next()).map(name).transpose()
    }

    /// The path in `folder` for a file called `name`: another name when that
    /// one is taken.
    pub async fn vacant(folder: String, name: String) -> Result<String, String> {
        blocking(move || file_download::vacant(Path::new(&folder), &name)).await.map_err(text).and_then(self::name)
    }

    /// Saves what the Server answers at `path`: to a POST of `body`, or a GET
    /// without one. `progress` hears the bytes saved and how many there are, 0
    /// while nobody knows. Resolves with None once it is saved, or with the
    /// status the Server refused it with.
    pub async fn save(
        download: Instance<FileDownload>,
        url: String,
        headers: BTreeMap<String, String>,
        body: Option<String>,
        path: String,
        #[args(saved, total)] progress: Callback<(f64, f64)>,
    ) -> Result<Option<u32>, String> {
        let download = download.with(|download| download.0.clone());
        let request = Request { url, headers: headers.into_iter().collect(), body };
        let saving = blocking({
            let download = download.clone();
            move || download.save(&request, Path::new(&path))
        });
        match follow(saving, || download.progress(), || download.is_aborted(), &progress).await? {
            Some(Ok(())) => Ok(None),
            Some(Err(Error::Refused(status))) => Ok(Some(status.into())),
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

fn name(path: PathBuf) -> Result<String, String> {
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
