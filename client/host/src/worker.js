// The host's worker (built into host.js by scripts/build-host.mjs, after
// blake3-wasm's wasm-bindgen glue). Hashing reads the file here, never on the
// page thread (D11, S7). `__BLAKE3_WASM__` is the base64 module.
initSync({ module: Uint8Array.from(atob(__BLAKE3_WASM__), (c) => c.charCodeAt(0)) });

async function hash(file, chunkSize) {
  const hasher = new StreamingHasher();
  try {
    for (let at = 0; at < file.size; at += chunkSize) {
      hasher.update(new Uint8Array(await file.slice(at, at + chunkSize).arrayBuffer()));
    }
    return hasher.finalize();
  } catch (error) {
    hasher.free();
    throw error;
  }
}

self.onmessage = async ({ data }) => {
  try {
    self.postMessage({ requestId: data.requestId, digest: await hash(data.file, data.chunkSize) });
  } catch (error) {
    self.postMessage({ requestId: data.requestId, error: String(error?.message ?? error) });
  }
};
