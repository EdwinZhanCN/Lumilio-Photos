//! `crates/content-hash` for the web host's worker, which reads the file and
//! hands it over slice by slice.
use content_hash::ContentHasher;
use wasm_bindgen::prelude::*;

#[wasm_bindgen]
#[derive(Default)]
pub struct StreamingHasher(ContentHasher);

#[wasm_bindgen]
impl StreamingHasher {
    #[wasm_bindgen(constructor)]
    pub fn new() -> Self {
        Self::default()
    }

    pub fn update(&mut self, bytes: &[u8]) {
        self.0.update(bytes);
    }

    /// The hash as hex; frees the hasher.
    pub fn finalize(self) -> String {
        self.0.finish()
    }
}
