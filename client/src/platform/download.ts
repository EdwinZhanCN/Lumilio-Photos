// Saves a Server file (an original, an export) as a download (D10).
import { host, openUrl, platform } from "nsh";
import { pickSavePath } from "nsh/desktop";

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
 * Studio's export: the original at `url` developed on the CPU, turned,
 * framed and drawn over, then saved. On the web the host's export worker does
 * it and the browser downloads it as `filename`; a desktop app first asks where
 * to save it. Resolves with what was saved, or null when the user chose no
 * place.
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
}): Promise<{ name: string; size: number } | null> {
  if (platform.os === "web") return host.call<{ name: string; size: number }>("studio.export", options, { timeout: 0 });
  const path = await pickSavePath({ fileName: options.filename });
  if (path === null) return null;
  const size = await (await studioRender()).export(JSON.stringify({ type: "image/jpeg", quality: 0.92, ...options }), path);
  return { name: path.split(/[\\/]/).pop()!, size };
}

/** Opens a page of the web (a licence, the project) outside the app. */
export async function openExternal(url: string): Promise<void> {
  await openUrl(url);
}
