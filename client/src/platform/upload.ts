// Chunked upload of a picked file (D10). On the web the host's worker reads
// and sends it; Stop aborts the request in flight (fixes web/'s
// uploadFileInChunks, which took no signal).
import { host, platform } from "nsh";
import { localFile, type PickedFile } from "./files";

export interface UploadOptions {
  url: string;
  headers?: Record<string, string>;
  /** Bytes per request (the host's default: web/'s 5 MiB fallback). */
  chunkSize?: number;
  onProgress?: (sent: number, total: number) => void;
  signal?: AbortSignal;
}

let next = 0;

export async function uploadFile(file: PickedFile, options: UploadOptions): Promise<void> {
  options.signal?.throwIfAborted();
  if (platform.os !== "web") return uploadLocal(file, options);
  const uploadId = `app${++next}`;
  const stop = host.on<{ uploadId: string; sent: number; total: number }>("upload.progress", (event) => {
    if (event.uploadId === uploadId) options.onProgress?.(event.sent, event.total);
  });
  const abort = () => void host.call("upload.abort", { uploadId }).catch(() => null);
  options.signal?.addEventListener("abort", abort, { once: true });
  try {
    await host.call(
      "upload.send",
      {
        uploadId,
        id: file.id,
        url: options.url,
        headers: options.headers,
        chunkSize: options.chunkSize,
      },
      { timeout: 0 },
    );
  } finally {
    stop();
    options.signal?.removeEventListener("abort", abort);
  }
}

// Native: the same requests from the app's own fetch (no hash header yet).
async function uploadLocal(file: PickedFile, options: UploadOptions) {
  const blob = localFile(file);
  if (!blob) throw new Error("unknown file");
  const chunkSize = options.chunkSize ?? 5 * 1024 * 1024;
  for (let sent = 0; sent < blob.size; sent += chunkSize) {
    const part = blob.slice(sent, sent + chunkSize);
    const end = sent + part.size;
    const response = await fetch(options.url, {
      method: "POST",
      body: part,
      headers: { ...options.headers, "Content-Range": `bytes ${sent}-${end - 1}/${blob.size}` },
      signal: options.signal,
    });
    if (!response.ok) throw new Error(`chunk rejected: ${response.status}`);
    options.onProgress?.(end, blob.size);
  }
}

export interface FormPart {
  /** The form field (web/'s `single_<session>` or `chunk_<session>_<i>_<n>`). */
  name: string;
  file: PickedFile;
  /** A byte range of the file (a chunk); the whole file without. */
  start?: number;
  end?: number;
  filename?: string;
}

/**
 * The Server's multipart upload: fields, then files or byte ranges of them,
 * sent by the host with progress. Resolves with the HTTP status and the JSON
 * body; Stop (`signal`) aborts it. Web only for now; native hosts later.
 */
export async function uploadForm(
  url: string,
  options: { headers?: Record<string, string>; fields?: Record<string, string>; parts: FormPart[]; onProgress?: (sent: number, total: number) => void; signal?: AbortSignal },
): Promise<{ status: number; body: unknown }> {
  options.signal?.throwIfAborted();
  const uploadId = `form${++next}`;
  const stop = host.on<{ uploadId: string; sent: number; total: number }>("upload.progress", (event) => {
    if (event.uploadId === uploadId) options.onProgress?.(event.sent, event.total);
  });
  const abort = () => void host.call("upload.abort", { uploadId }).catch(() => null);
  options.signal?.addEventListener("abort", abort, { once: true });
  try {
    return await host.call<{ status: number; body: unknown }>(
      "upload.form",
      {
        uploadId,
        url,
        headers: options.headers,
        fields: options.fields,
        parts: options.parts.map((part) => ({ name: part.name, id: part.file.id, start: part.start, end: part.end, filename: part.filename ?? part.file.name })),
      },
      { timeout: 0 },
    );
  } finally {
    stop();
    options.signal?.removeEventListener("abort", abort);
  }
}
