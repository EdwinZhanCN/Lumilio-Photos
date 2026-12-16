// The host's worker (built into host.js by scripts/build-host.mjs, after the
// frozen BLAKE3 wasm-bindgen glue). Hashing and uploads read the file here,
// never on the page thread (D11, S7). `__BLAKE3_WASM__` is the base64 module.
initSync({ module: Uint8Array.from(atob(__BLAKE3_WASM__), (c) => c.charCodeAt(0)) });

const controllers = new Map();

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

// Chunked upload: one request per chunk with Content-Range; the last carries
// the BLAKE3 digest. An abort ends the request in flight (plan: the frozen
// web/ could not stop a chunked upload mid-file).
async function upload(job) {
  const controller = new AbortController();
  controllers.set(job.uploadId, controller);
  let hasher = new StreamingHasher();
  try {
    const { file, url, headers = {}, chunkSize, method = "POST" } = job;
    let sent = 0;
    do {
      const part = file.slice(sent, sent + chunkSize);
      hasher.update(new Uint8Array(await part.arrayBuffer()));
      const end = sent + part.size;
      const chunkHeaders = { ...headers, "Content-Range": `bytes ${sent}-${end - 1}/${file.size}` };
      if (end >= file.size) {
        chunkHeaders["X-Content-Hash"] = hasher.finalize();
        hasher = null;
      }
      const response = await fetch(url, { method, body: part, headers: chunkHeaders, signal: controller.signal, credentials: "include" });
      if (!response.ok) throw new Error(`chunk rejected: ${response.status}`);
      sent = end;
      self.postMessage({ uploadId: job.uploadId, progress: sent, total: file.size });
    } while (sent < file.size);
    self.postMessage({ uploadId: job.uploadId, done: true });
  } finally {
    hasher?.free();
    controllers.delete(job.uploadId);
  }
}

self.onmessage = async ({ data }) => {
  try {
    if (data.type === "hash") self.postMessage({ requestId: data.requestId, digest: await hash(data.file, data.chunkSize) });
    else if (data.type === "upload") await upload(data);
    else if (data.type === "abort") controllers.get(data.uploadId)?.abort();
  } catch (error) {
    const aborted = error?.name === "AbortError";
    self.postMessage({ requestId: data.requestId, uploadId: data.uploadId, error: aborted ? "aborted" : String(error?.message ?? error) });
  }
};
