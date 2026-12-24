//! The content hash that names a file's bytes to the Server: BLAKE3, as
//! lower-case hex. The web host's worker feeds it slices of a `File`
//! (`host/crates/blake3-wasm`); a native app has it read the file
//! (`crates/file-upload`).
use std::{
    io::{self, Read},
    path::Path,
};

/// What is read from a file at a time: large enough that a disk streams and
/// BLAKE3 works on many of its 1 KiB chunks at once.
const BUFFER: usize = 1024 * 1024;

/// A hash fed piece by piece, so a file is never whole in memory.
#[derive(Default)]
pub struct ContentHasher(blake3::Hasher);

impl ContentHasher {
    pub fn update(&mut self, bytes: &[u8]) {
        self.0.update(bytes);
    }

    pub fn finish(&self) -> String {
        self.0.finalize().to_hex().to_string()
    }
}

/// Hashes everything `reader` gives.
pub fn hash_reader(mut reader: impl Read) -> io::Result<String> {
    let mut hasher = ContentHasher::default();
    let mut buffer = vec![0; BUFFER];
    loop {
        match reader.read(&mut buffer) {
            Ok(0) => return Ok(hasher.finish()),
            Ok(n) => hasher.update(&buffer[..n]),
            Err(error) if error.kind() == io::ErrorKind::Interrupted => {}
            Err(error) => return Err(error),
        }
    }
}

/// Hashes a file, holding one buffer of it at a time.
pub fn hash_file(path: &Path) -> io::Result<String> {
    hash_reader(std::fs::File::open(path)?)
}

#[cfg(test)]
mod tests {
    use super::*;

    /// The input of BLAKE3's published test vectors: 0, 1, ..., 250, 0, ...
    fn input(length: usize) -> Vec<u8> {
        (0..length).map(|i| (i % 251) as u8).collect()
    }

    // The first 32 bytes of the reference implementation's test_vectors.json.
    const EMPTY: &str = "af1349b9f5f9a1a6a0404dea36dcc9499bcb25c9adc112b7cc9a93cae41f3262";
    const LENGTH_1024: &str = "42214739f095a406f3fc83deb889744ac00df831c10daa55189b5d121c855af7";

    #[test]
    fn matches_the_published_vectors() {
        assert_eq!(hash_reader(&input(0)[..]).unwrap(), EMPTY);
        assert_eq!(hash_reader(&input(1024)[..]).unwrap(), LENGTH_1024);
    }

    #[test]
    fn pieces_hash_as_the_whole() {
        let bytes = input(3 * BUFFER + 12_345);
        let whole = hash_reader(&bytes[..]).unwrap();
        for size in [1000, 5 * 1024 * 1024 / 7, BUFFER, bytes.len()] {
            let mut hasher = ContentHasher::default();
            bytes.chunks(size).for_each(|piece| hasher.update(piece));
            assert_eq!(hasher.finish(), whole, "pieces of {size}");
        }
    }

    #[test]
    fn a_file_hashes_as_its_bytes_and_a_missing_one_fails() {
        let path = std::env::temp_dir().join(format!("content-hash-{}", std::process::id()));
        let bytes = input(BUFFER + 1);
        std::fs::write(&path, &bytes).unwrap();
        let hash = hash_file(&path);
        std::fs::remove_file(&path).unwrap();
        assert_eq!(hash.unwrap(), hash_reader(&bytes[..]).unwrap());
        assert_eq!(hash_file(&path).unwrap_err().kind(), io::ErrorKind::NotFound);
    }
}
