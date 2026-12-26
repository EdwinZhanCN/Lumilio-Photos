use content_hash::hash_reader;
use std::{
    fmt, fs, io,
    path::{Path, PathBuf},
    time::UNIX_EPOCH,
};

/// Which contents of a file are meant. A file that was written since has
/// another version.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Version {
    pub size: u64,
    /// When it was last written, in milliseconds since the epoch.
    pub modified: f64,
}

impl Version {
    pub(crate) fn of(metadata: &fs::Metadata) -> io::Result<Self> {
        let modified = match metadata.modified()?.duration_since(UNIX_EPOCH) {
            Ok(after) => after.as_secs_f64(),
            Err(before) => -before.duration().as_secs_f64(),
        };
        Ok(Self { size: metadata.len(), modified: modified * 1000.0 })
    }
}

/// A file the user gave.
#[derive(Clone, Debug, PartialEq)]
pub struct File {
    pub path: PathBuf,
    pub name: String,
    /// From the folder it was given in, that folder's name first, with `/`
    /// between names; the file's name for one given itself.
    pub relative: String,
    pub version: Version,
}

/// What could not be read.
#[derive(Debug)]
pub struct FileError {
    pub path: PathBuf,
    pub error: io::Error,
}

impl std::error::Error for FileError {}

impl fmt::Display for FileError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}: {}", self.path.display(), self.error)
    }
}

pub(crate) fn at(path: &Path) -> impl FnOnce(io::Error) -> FileError {
    let path = path.to_owned();
    move |error| FileError { path, error }
}

/// The files at `paths` and, in order of their names, those in the folders
/// among them. In a folder, links are not followed and hidden entries are left
/// out: a camera's card or a disk macOS wrote to is full of `._` companions
/// that end in `.jpg` and hold no picture.
pub fn find(paths: &[PathBuf]) -> Result<Vec<File>, FileError> {
    let mut found = vec![];
    for path in paths {
        let name = name_of(path)?;
        visit(path, name, fs::metadata(path).map_err(at(path))?, &mut found)?;
    }
    Ok(found)
}

fn visit(path: &Path, relative: String, metadata: fs::Metadata, found: &mut Vec<File>) -> Result<(), FileError> {
    if metadata.is_file() {
        let version = Version::of(&metadata).map_err(at(path))?;
        found.push(File { path: path.to_owned(), name: name_of(path)?, relative, version });
    } else if metadata.is_dir() {
        let mut entries = fs::read_dir(path).and_then(Iterator::collect::<io::Result<Vec<_>>>).map_err(at(path))?;
        entries.sort_by_key(fs::DirEntry::file_name);
        for entry in entries {
            let path = entry.path();
            let name = name_of(&path)?;
            // Not the metadata of what a link points to.
            let metadata = entry.metadata().map_err(at(&path))?;
            if !name.starts_with('.') && !metadata.is_symlink() {
                visit(&path, format!("{relative}/{name}"), metadata, found)?;
            }
        }
    }
    Ok(())
}

fn name_of(path: &Path) -> Result<String, FileError> {
    // The Server and the app take names as text.
    let name = path.file_name().and_then(|name| name.to_str());
    name.map(str::to_owned).ok_or_else(|| at(path)(io::ErrorKind::InvalidFilename.into()))
}

/// A file's content hash, and the version it is of.
#[derive(Clone, Debug, PartialEq)]
pub struct Hashed {
    pub hash: String,
    pub version: Version,
}

/// Hashes the file at `path`; fails when it is written meanwhile.
pub fn hash(path: &Path) -> Result<Hashed, FileError> {
    let read = || {
        let file = fs::File::open(path)?;
        let version = Version::of(&file.metadata()?)?;
        let hash = hash_reader(&file)?;
        unchanged(&file, version)?;
        Ok(Hashed { hash, version })
    };
    read().map_err(at(path))
}

/// Fails when `file` is no longer at `version`.
pub(crate) fn unchanged(file: &fs::File, version: Version) -> io::Result<()> {
    if Version::of(&file.metadata()?)? == version { Ok(()) } else { Err(io::Error::other("the file changed while it was read")) }
}
