// An upload job (web/'s runUploadProcess and upload transport on nsh): each
// file is hashed (BLAKE3, the host's worker), files up to 10 MiB go in
// multipart batches to /api/v1/assets/batch (`single_<session>`), larger ones
// open an upload session (/assets/batch/sessions) and send their chunks
// (`chunk_<session>_<i>_<n>`, up to the Server's in-flight limit, retried with
// backoff). Accepted files then wait for their receipts to materialize.
// Differences from web/: a fixed batch of ten small files (web/ sizes batches
// adaptively), no duplicate precheck yet (advisory there), and receipts are
// polled instead of streamed.
import { signal } from "nsh";
import type { components } from "lumilio-api";
import { api, session } from "../../lib/session";
import type { PickedFile } from "../../platform/files";
import { hashFile } from "../../platform/hash";
import { uploadForm } from "../../platform/upload";
import type { FileUploadProgress } from "./types";

type BatchResult = components["schemas"]["BatchUploadResultDTO"];
type UploadConfig = components["schemas"]["UploadConfigResponseDTO"];

/** web/'s shouldUseChunks threshold. */
export const CHUNK_THRESHOLD = 10 * 1024 * 1024;
const FALLBACK_CHUNK_SIZE = 5 * 1024 * 1024;
const FALLBACK_MAX_IN_FLIGHT = 3;
const BATCH_FILES = 10;

/** Bumped when uploads materialized, so walls showing the library reload. */
export const libraryVersion = signal(0);

/** A v4-shaped id without dashes in odd places: the Server parses `chunk_<id>_<i>_<n>`. */
export function sessionId(): string {
  const random = globalThis.crypto?.randomUUID?.();
  if (random) return random;
  const hex = Array.from({ length: 32 }, () => Math.floor(Math.random() * 16).toString(16)).join("");
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-4${hex.slice(13, 16)}-a${hex.slice(17, 20)}-${hex.slice(20)}`;
}

async function uploadConfig(): Promise<{ chunkSize: number; maxInFlight: number }> {
  const { data } = await api.GET("/api/v1/assets/batch/config");
  const config = data as UploadConfig | undefined;
  const positive = (value: number | undefined, fallback: number) => (typeof value === "number" && value > 0 ? Math.floor(value) : fallback);
  return { chunkSize: positive(config?.chunk_size, FALLBACK_CHUNK_SIZE), maxInFlight: positive(config?.max_in_flight_requests, FALLBACK_MAX_IN_FLIGHT) };
}

export interface UploadCallbacks {
  onProgress: (fileIndex: number, update: Partial<FileUploadProgress>) => void;
}

interface Planned {
  index: number;
  file: PickedFile;
  session: string;
  hash?: string;
}

const batchUrl = () => `${session.origin}/api/v1/assets/batch`;

/** web/'s result rule: accepted with a receipt, or a duplicate; anything else failed. */
const accepted = (result: BatchResult) => result.success && (Boolean(result.receipt_id) || result.status === "duplicate");

/** Runs one job; resolves with the receipts that materialized and the failures. */
export async function runUpload(
  files: PickedFile[],
  options: { repositoryId?: string; signal?: AbortSignal } & UploadCallbacks,
): Promise<{ completed: number; failed: number }> {
  const config = await uploadConfig();
  const fields: Record<string, string> = options.repositoryId ? { repository_id: options.repositoryId } : {};
  const receipts = new Map<string, number>();
  let failed = 0;
  const fail = (index: number, error: string) => {
    failed++;
    options.onProgress(index, { status: "failed", progress: 0, error });
  };
  const record = (item: Planned, result: BatchResult | undefined) => {
    if (!result || !accepted(result)) return fail(item.index, result?.message ?? "upload failed");
    options.onProgress(item.index, { status: result.status === "duplicate" ? "duplicate" : "processing", progress: 100 });
    if (result.receipt_id) receipts.set(result.receipt_id, item.index);
  };

  async function sendBatch(items: Planned[]) {
    items.forEach((item) => options.onProgress(item.index, { status: "uploading" }));
    try {
      const { status, body } = await uploadForm(batchUrl(), {
        headers: session.authHeaders(),
        fields,
        parts: items.map((item) => ({ name: `single_${item.session}`, file: item.file })),
        signal: options.signal,
        onProgress: (sent, total) => items.forEach((item) => options.onProgress(item.index, { progress: Math.round((sent * 100) / Math.max(total, 1)) })),
      });
      if (status < 200 || status >= 300) throw new Error(`batch rejected: ${status}`);
      const results = (body as { results?: BatchResult[] } | null)?.results ?? [];
      for (const item of items) {
        record(item, results.find((result) => result.session_id === item.session) ?? results.find((result) => result.file_name === item.file.name));
      }
    } catch (error) {
      items.forEach((item) => fail(item.index, String((error as Error).message ?? error)));
    }
  }

  async function sendChunked(item: Planned) {
    options.onProgress(item.index, { status: "uploading" });
    const totalChunks = Math.ceil(item.file.size / config.chunkSize);
    try {
      const created = await api.POST("/api/v1/assets/batch/sessions", {
        body: {
          session_id: item.session,
          filename: item.file.name,
          total_size: item.file.size,
          total_chunks: totalChunks,
          content_type: item.file.type,
          repository_id: options.repositoryId,
          client_fingerprint: item.hash,
        },
      });
      if (!created.data) throw created.error ?? new Error("session failed");
      if (created.data.status === "completed" && created.data.receipt_id) {
        record(item, { success: true, content_hash: "", receipt_id: created.data.receipt_id, status: "processing" });
        return;
      }
      const done = new Set(created.data.received_chunks ?? []);
      const pending = Array.from({ length: totalChunks }, (_, i) => i).filter((i) => !done.has(i));
      // Every chunk arrived but the answer was lost: replay the last to finalize.
      if (pending.length === 0 && totalChunks > 0) pending.push(totalChunks - 1);
      let last: BatchResult | undefined;
      let completed = done.size;
      const sendChunk = async (chunk: number) => {
        const start = chunk * config.chunkSize;
        const end = Math.min(start + config.chunkSize, item.file.size);
        let lastError: unknown;
        for (let attempt = 0; attempt < 4; attempt++) {
          try {
            const { status, body } = await uploadForm(batchUrl(), {
              headers: { ...session.authHeaders(), "X-Upload-Fingerprint": item.hash ?? "" },
              fields,
              parts: [{ name: `chunk_${item.session}_${chunk}_${totalChunks}`, file: item.file, start, end }],
              signal: options.signal,
            });
            if (status < 200 || status >= 300) throw new Error(`chunk rejected: ${status}`);
            last = (body as { results?: BatchResult[] } | null)?.results?.[0] ?? last;
            completed++;
            options.onProgress(item.index, { progress: Math.min(100, Math.round((completed / totalChunks) * 100)) });
            return;
          } catch (error) {
            lastError = error;
            if (options.signal?.aborted) throw error;
            if (attempt < 3) await new Promise((resolve) => setTimeout(resolve, 300 * 2 ** attempt));
          }
        }
        throw lastError;
      };
      let next = 0;
      await Promise.all(
        Array.from({ length: Math.min(config.maxInFlight, pending.length) }, async () => {
          while (next < pending.length) await sendChunk(pending[next++]);
        }),
      );
      record(item, last);
    } catch (error) {
      fail(item.index, String((error as Error).message ?? error));
    }
  }

  const planned: Planned[] = files.map((file, index) => ({ index, file, session: sessionId() }));
  planned.forEach((item) => options.onProgress(item.index, { status: "pending", progress: 0, isChunked: item.file.size > CHUNK_THRESHOLD }));
  const tasks: Promise<void>[] = [];
  let buffer: Planned[] = [];
  for (const item of planned) {
    options.signal?.throwIfAborted();
    item.hash = await hashFile(item.file);
    if (item.file.size > CHUNK_THRESHOLD) tasks.push(sendChunked(item));
    else {
      buffer.push(item);
      if (buffer.length >= BATCH_FILES) {
        tasks.push(sendBatch(buffer));
        buffer = [];
      }
    }
  }
  if (buffer.length > 0) tasks.push(sendBatch(buffer));
  await Promise.all(tasks);

  // Accepted is not yet in the library: wait for each receipt's operation.
  let completed = 0;
  const waiting = new Set(receipts.keys());
  const deadline = Date.now() + 10 * 60 * 1000;
  while (waiting.size > 0 && Date.now() < deadline && !options.signal?.aborted) {
    const ids = [...waiting].slice(0, 100);
    const { data } = await api.GET("/api/v1/assets/batch/operations", { params: { query: { receipt_ids: ids.join(",") } } } as never);
    for (const operation of (data as { operations?: { receipt_id: string; terminal: boolean; success: boolean; error?: string }[] } | undefined)?.operations ?? []) {
      if (!operation.terminal || !waiting.has(operation.receipt_id)) continue;
      waiting.delete(operation.receipt_id);
      const index = receipts.get(operation.receipt_id)!;
      if (operation.success) {
        completed++;
        options.onProgress(index, { status: "completed", progress: 100 });
      } else fail(index, operation.error ?? "processing failed");
    }
    if (waiting.size > 0) await new Promise((resolve) => setTimeout(resolve, 1000));
  }
  if (completed > 0) libraryVersion.set(libraryVersion() + 1);
  return { completed, failed };
}
