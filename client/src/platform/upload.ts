// The Server's multipart upload of picked files (D10): the web host sends it
// with the browser's request, a desktop app with ext/lumilio-files, which
// streams the files from the disk. That crate is linked on the desktops only,
// so it loads where it is used.
import { host, platform } from "nsh";
import type { PickedFile } from "./files";

export interface FormPart {
  /** The form field (web/'s `single_<session>` or `chunk_<session>_<i>_<n>`). */
  name: string;
  file: PickedFile;
  /** A byte range of the file (a chunk); the whole file without. */
  start?: number;
  end?: number;
  filename?: string;
}

export interface FormOptions {
  headers?: Record<string, string>;
  fields?: Record<string, string>;
  parts: FormPart[];
  onProgress?: (sent: number, total: number) => void;
  signal?: AbortSignal;
}

let next = 0;

/**
 * Posts text fields, then files or byte ranges of them, with progress.
 * Resolves with the HTTP status and the JSON body; Stop (`signal`) ends the
 * request in flight.
 */
export async function uploadForm(url: string, options: FormOptions): Promise<{ status: number; body: unknown }> {
  options.signal?.throwIfAborted();
  if (platform.os !== "web") return sendForm(url, options);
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

async function sendForm(url: string, { headers = {}, fields = {}, parts, onProgress, signal }: FormOptions) {
  const { Files, FormUpload } = await import("lumilio-files");
  signal?.throwIfAborted();
  using upload = new FormUpload();
  const abort = () => upload.abort();
  signal?.addEventListener("abort", abort, { once: true });
  try {
    const files = parts.map(({ name, file, start, end, filename = file.name }) => ({ name, path: file.id, filename, start, end, size: file.size, modified: file.modified ?? 0 }));
    const { status, body } = await Files.send(upload, url, headers, fields, files, (sent, total) => onProgress?.(sent, total));
    return { status, body: parse(body) };
  } finally {
    signal?.removeEventListener("abort", abort);
  }
}

/** The JSON in an answer; `null` when it is none, as the web host has it. */
function parse(body: string): unknown {
  try {
    return JSON.parse(body);
  } catch {
    return null;
  }
}
