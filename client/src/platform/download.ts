// Saves a Server file (an original, an export) as a download (D10).
import { host, openUrl, platform } from "nsh";

/** Save locally generated text without putting it in a URL or sending it to the Server. */
export async function downloadText(text: string, filename: string): Promise<void> {
  await host.call("download.text", { text, filename });
}

export async function download(url: string, filename?: string): Promise<void> {
  if (platform.os === "web") await host.call("download.url", { url, filename });
  else await openUrl(url);
}

/**
 * Saves what the Server answers to a request with a body (the bulk archive):
 * the host fetches it with the session's headers and names it as the Server
 * does. Returns the saved name. Web only for now; native hosts come later.
 */
export async function downloadPost(url: string, body: unknown, headers: Record<string, string>, filename: string): Promise<string> {
  return host.call<string>("download.fetch", { url, method: "POST", headers: { "Content-Type": "application/json", ...headers }, body: JSON.stringify(body), filename }, { timeout: 0 });
}

/** Saves an authenticated GET (a backup) under `filename`, as web/ names it. */
export async function downloadAuthenticated(url: string, headers: Record<string, string>, filename: string): Promise<string> {
  return host.call<string>("download.fetch", { url, method: "GET", headers, filename, useFilename: true }, { timeout: 0 });
}

/** Reloads the whole page (web only): every cached fact changed (a restore). */
export function reloadPage(): void {
  void host.call("page.reload", {}).catch(() => null);
}

/** Sample the developed preview under each overlay caption, in output fractions. */
export function sampleStudioInk(options: {
  url: string;
  adjustments: Record<string, number>;
  crop: { x: number; y: number; width: number; height: number } | null;
  rotation: number;
  flipHorizontal: boolean;
  flipVertical: boolean;
  canvas: unknown;
  regions: { x: number; y: number; width: number; height: number }[];
}): Promise<number[]> {
  return host.call<number[]>("studio.sample", options, { timeout: 5000 });
}

/**
 * Studio's export (web only): the host's export worker develops the original
 * at `url` with the frozen studio-wasm CPU develop, turned and flipped, and
 * saves it as `filename`. Resolves with what was saved.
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
}): Promise<{ name: string; size: number }> {
  return host.call<{ name: string; size: number }>("studio.export", options, { timeout: 0 });
}

/** Opens a page of the web (a licence, the project) outside the app. */
export async function openExternal(url: string): Promise<void> {
  await openUrl(url);
}
