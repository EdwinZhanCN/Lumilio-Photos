import init, { StreamingHasher } from "./blake3_wasm.js";

const ready = init();
const chunkSize = 5 * 1024 * 1024;

self.onmessage = async ({ data: { file, index } }) => {
  let hasher;
  try {
    await ready;
    hasher = new StreamingHasher();
    const reader = new FileReaderSync();
    let sent = 0;
    do {
      const part = file.slice(sent, sent + chunkSize);
      hasher.update(new Uint8Array(reader.readAsArrayBuffer(part)));
      const end = sent + part.size;
      const headers = {};
      if (end === file.size) {
        headers["X-Content-Hash"] = hasher.finalize();
        hasher = null;
      }
      const response = await fetch(`/sink/${index}/${sent}`, { method: "POST", body: part, headers });
      if (!response.ok) throw new Error("Chunk rejected " + response.status);
      sent = end;
      self.postMessage({ sent });
    } while (sent < file.size);
    self.postMessage({ done: true });
  } catch (error) {
    hasher?.free();
    self.postMessage({ error: String(error) });
  }
};
