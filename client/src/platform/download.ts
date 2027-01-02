// Saves files on this computer: the browser does it on the web, and in a
// desktop app ext/lumilio-files, which streams them to the place the user
// chose, so a file is never in the app's memory. That crate is linked on the
// desktops only, so it loads where it is used. Features download with
// src/lib/download.ts, which signs the requests and says how it went.
import { host, openUrl, platform } from "nsh";
import { pickSavePath } from "nsh/desktop";

/** Save locally generated text without putting it in a URL or sending it to the Server; a desktop app asks where first. */
export async function downloadText(text: string, filename: string): Promise<void> {
  if (platform.os === "web") return void (await host.call("download.text", { text, filename }));
  const destination = await chooseDestination([filename]);
  if (destination) await (await files()).Downloads.write(destination.path, text);
}

/** What asks the Server for a file: a POST of `body` as JSON, or a GET without one. */
export interface DownloadRequest {
  url: string;
  headers?: Record<string, string>;
  body?: unknown;
}

/** The Server refused a download. */
export class DownloadRefused extends Error {
  constructor(readonly status: number) {
    super(`download failed: ${status}`);
  }
}

/** Whether the browser saves files, where and how it likes. */
export const browserDownloads = platform.os === "web";

/** Has the browser follow a link to a file (web). */
export async function downloadLink(url: string, filename: string): Promise<void> {
  await host.call("download.url", { url, filename });
}

/**
 * Has the host fetch a file with the session's headers and the browser save it
 * (web). The answer to a POST (an archive) is called what the Server calls it,
 * that to a GET `filename`.
 */
export async function downloadFetched({ url, headers, body }: DownloadRequest, filename: string): Promise<void> {
  const request = body === undefined ? { method: "GET", headers, useFilename: true } : { method: "POST", headers: { "Content-Type": "application/json", ...headers }, body: JSON.stringify(body) };
  try {
    await host.call("download.fetch", { url, filename, ...request }, { timeout: 0 });
  } catch (error) {
    // host.js says so in its message, the only thing of its errors that comes here.
    const status = /download failed: (\d+)/.exec(String(error))?.[1];
    throw status ? new DownloadRefused(Number(status)) : error;
  }
}

const files = () => import("lumilio-files");

/** Where files go: one at the path, several in the folder there. */
export interface Destination {
  path: string;
  folder: boolean;
}

/** Asks where files called `names` go (desktop); `null` when the user chose no place. */
export async function chooseDestination(names: string[]): Promise<Destination | null> {
  const { Downloads } = await files();
  const folder = names.length > 1;
  const path = folder ? await Downloads.chooseFolder() : await Downloads.chooseFile(names[0]);
  return path === null ? null : { path, folder };
}

/**
 * Streams what the Server answers to `destination` (desktop), in a folder as
 * `name` or the like when that is taken. Resolves with the file's path.
 * `total` is 0 while nobody knows it.
 */
export async function saveDownload(
  { url, headers = {}, body }: DownloadRequest,
  destination: Destination,
  name: string,
  { onProgress, signal }: { onProgress: (saved: number, total: number) => void; signal: AbortSignal },
): Promise<string> {
  const { Downloads, FileDownload } = await files();
  signal.throwIfAborted();
  using download = new FileDownload();
  const abort = () => download.abort();
  signal.addEventListener("abort", abort, { once: true });
  try {
    const json = body === undefined ? null : JSON.stringify(body);
    const { path, refused } = await Downloads.save(
      download,
      url,
      json === null ? headers : { "Content-Type": "application/json", ...headers },
      json,
      destination.path,
      destination.folder ? name : null,
      onProgress,
    );
    if (path == null) throw new DownloadRefused(refused ?? 0);
    return path;
  } finally {
    signal.removeEventListener("abort", abort);
  }
}

/** Shows the file at `path` in the system's file manager (desktop). */
export async function showInFolder(path: string): Promise<void> {
  await (await files()).Downloads.show(path);
}

/** Reloads the whole page (web only): every cached fact changed (a restore). */
export function reloadPage(): void {
  void host.call("page.reload", {}).catch(() => null);
}

/** Sample the developed preview under each overlay caption, in output fractions. */
export async function sampleStudioInk(options: {
  url: string;
  adjustments: Record<string, number>;
  crop: { x: number; y: number; width: number; height: number } | null;
  rotation: number;
  flipHorizontal: boolean;
  flipVertical: boolean;
  canvas: unknown;
  regions: { x: number; y: number; width: number; height: number }[];
}): Promise<number[]> {
  if (platform.os !== "web") return (await studioRender()).sample(JSON.stringify(options));
  return host.call<number[]>("studio.sample", options, { timeout: 5000 });
}

/** ext/lumilio-studio, which is linked on the desktops only. */
const studioRender = async () => (await import("lumilio-studio")).StudioRender;

/**
 * Studio's export: the photo at `url` (features/studio's exportSource) developed on the CPU, turned,
 * framed and drawn over, then saved. On the web the host's export worker does
 * it and the browser downloads it as `filename`; a desktop app first asks where
 * to save it. Resolves with what was saved, and its path in a desktop app, or
 * null when the user chose no place.
 */
export async function exportDeveloped(options: {
  url: string;
  filename: string;
  adjustments: Record<string, number>;
  /** In source pixels, applied before turning (web/'s applyGeometry). */
  crop?: { x: number; y: number; width: number; height: number } | null;
  rotation: number;
  flipHorizontal: boolean;
  flipVertical: boolean;
  type?: "image/jpeg" | "image/png" | "image/webp";
  quality?: number;
  /** The long edge after the crop, in pixels; 0 keeps the cropped size. */
  maxEdge?: number;
  /** Text and logo layers drawn over the composed image (fractions of its size). */
  layers?: unknown[];
  /** Rasterizable SVG logo definitions referenced by the layers. */
  logos?: { key: string; svg: string; aspect: number; color: string | null }[];
  /** The frame around the photo (web/'s CanvasSpec), or null for none. */
  canvas?: unknown;
  /** Studio's bundled faces; the worker loads those the layers name. */
  fonts?: { family: string; weight: number; style: "normal" | "italic"; url: string }[];
}): Promise<{ name: string; size: number; path?: string } | null> {
  if (platform.os === "web") return host.call<{ name: string; size: number }>("studio.export", options, { timeout: 0 });
  const path = await pickSavePath({ fileName: options.filename });
  if (path === null) return null;
  const size = await (await studioRender()).export(JSON.stringify({ type: "image/jpeg", quality: 0.92, ...options }), path);
  return { name: fileName(path), size, path };
}

/** The last name of a path of this computer's. */
export const fileName = (path: string): string => path.split(/[\\/]/).pop()!;

/** Opens a page of the web (a licence, the project) outside the app. */
export async function openExternal(url: string): Promise<void> {
  await openUrl(url);
}
