//! Content hashes for native apps (the web host's worker computes them on the
//! web): of a file by its path, or of bytes the app holds.
use content_hash::ContentHasher;
use nsh_core::prelude::*;
use std::path::Path;

#[native_module("lumilio-hash")]
fn native(registry: &mut Registry) {
    registry.class::<ContentHash>().module::<Files>();
}

/// The hash of bytes given piece by piece.
#[class]
#[derive(Default)]
pub struct ContentHash(ContentHasher);

#[class]
impl ContentHash {
    /// The hash of nothing yet.
    pub fn new() -> Self {
        Self::default()
    }

    /// Adds the next bytes.
    pub fn update(&mut self, bytes: Vec<u8>) {
        self.0.update(&bytes);
    }

    /// The hash of the bytes so far, as hex.
    pub fn finish(&self) -> String {
        self.0.finish()
    }
}

/// Files on this computer.
#[module]
pub struct Files;

#[module]
impl Files {
    /// Hashes the file at `path`, read on another thread a piece at a time.
    pub async fn hash(path: String) -> Result<String, String> {
        blocking(move || content_hash::hash_file(Path::new(&path)).map_err(|error| format!("{path}: {error}"))).await.map_err(|error| error.to_string())?
    }
}
