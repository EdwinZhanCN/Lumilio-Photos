// Downloading the Server's files. The browser takes one over and shows how it
// goes; a desktop app asks where it goes, then saves it while the user goes on,
// and shows that it is under way and how it went itself.
import { signal } from "nsh";
import { t } from "nsh/i18n";
import {
  browserDownloads,
  chooseDestination,
  downloadFetched,
  downloadLink,
  DownloadRefused,
  fileName,
  saveDownload,
  showInFolder,
  type Destination,
  type DownloadRequest,
} from "../platform/download";
import { formatBytes } from "./format";
import { tn } from "./i18n";
import { session } from "./session";
import { progressToast, toast } from "./toast";
import { noteTransfers } from "./transfers";

/** A file of the Server's. */
export interface ServerFile {
  /** What it is called. Empty: a browser goes by the Server's answer. */
  name: string;
  /** Made when its download starts, because choosing a place may take longer than a token lasts. */
  request: () => DownloadRequest | Promise<DownloadRequest>;
}

/** What the signed-in user may download at `path`; with a `body`, what the Server answers to a POST of it. */
export const serverFile = (name: string, path: string, body?: unknown): ServerFile => ({
  name,
  request: () => ({ url: session.origin + path, headers: session.authHeaders(), body }),
});

/**
 * Who has a download once it started: the browser, whose caller says so, or
 * the desktop app, which says itself how it goes. `null`: the user chose no
 * place for it, and there is none.
 */
export type Downloader = "browser" | "app" | null;

/** Downloads a file. Rejects when the browser's failed, or a desktop app could not ask where it goes. */
export async function downloadFile(file: ServerFile): Promise<Downloader> {
  if (!browserDownloads) return start([file]);
  await send(file, (request) => downloadFetched(request, file.name));
  return "browser";
}

/** {@link downloadFile} for files whose URL is all the browser needs, which it then streams. */
export async function downloadLinks(files: ServerFile[]): Promise<Downloader> {
  if (!browserDownloads) return start(files);
  for (const [index, file] of files.entries()) {
    // A browser drops downloads that start all at once.
    if (index > 0) await new Promise((resolve) => setTimeout(resolve, 300));
    await downloadLink((await file.request()).url, file.name);
  }
  return "browser";
}

const underWay = new Map<AbortController, Promise<void>>();
const downloading = signal(false);
noteTransfers(downloading);

/**
 * Ends the downloads under way, and waits until no part of them is on the disk
 * (desktop). One still waiting for a token has none, and is not waited for long.
 */
export async function endDownloads(): Promise<void> {
  if (underWay.size === 0) return;
  for (const control of underWay.keys()) control.abort();
  await Promise.race([Promise.all(underWay.values()), new Promise((resolve) => setTimeout(resolve, 2000))]);
}

async function start(files: ServerFile[]): Promise<Downloader> {
  const destination = await chooseDestination(files.map((file) => file.name));
  if (!destination) return null;
  const control = new AbortController();
  underWay.set(
    control,
    save(files, destination, control).finally(() => {
      underWay.delete(control);
      downloading.set(underWay.size > 0);
    }),
  );
  downloading.set(true);
  return "app";
}

/** Saves the files one after the other, each whether or not another failed, and says how it goes. */
async function save(files: ServerFile[], destination: Destination, control: AbortController): Promise<void> {
  const many = files.length > 1;
  const name = fileName(destination.path);
  const progress = signal("");
  const end = progressToast(many ? tn("download.savingFiles", files.length) : t("download.saving", { name }), progress, () => control.abort());
  const onProgress = (saved: number, total: number) => {
    if (!many) progress.set(total > 0 ? t("download.progress", { saved: formatBytes(saved, 1), total: formatBytes(total, 1) }) : formatBytes(saved, 1));
  };
  const paths: string[] = [];
  let failed = 0;
  let reason: string | undefined;
  for (const [index, file] of files.entries()) {
    if (many) progress.set(t("download.progress", { saved: index, total: files.length }));
    try {
      paths.push(await send(file, (request) => saveDownload(request, destination, file.name, { signal: control.signal, onProgress })));
    } catch (error) {
      if (control.signal.aborted) break;
      failed++;
      // Such as a full disk, in the system's words; a refusal says nothing more.
      if (!(error instanceof DownloadRefused) && error instanceof Error) reason = error.message;
    }
  }
  end();
  if (paths.length > 0) saySaved(paths);
  if (failed > 0) toast(many ? tn("download.failedFiles", failed) : t("download.failed", { name }), { tone: "danger", description: reason });
}

/** Sends a file's request; a sign-in that ran out is renewed once, as for the session's own requests. */
async function send<T>(file: ServerFile, download: (request: DownloadRequest) => Promise<T>): Promise<T> {
  try {
    return await download(await file.request());
  } catch (error) {
    if (!(error instanceof DownloadRefused && error.status === 401 && session.signedIn() && (await session.refresh()))) throw error;
    return download(await file.request());
  }
}

/** Says that the files at `paths` are on this computer, and shows them on request (desktop). */
export function saySaved(paths: string[]): void {
  toast(paths.length === 1 ? t("download.saved", { name: fileName(paths[0]) }) : tn("download.savedFiles", paths.length), {
    tone: "success",
    action: { label: t("download.show"), onPress: () => void showInFolder(paths[0]).catch(() => toast(t("download.showFailed"), { tone: "danger" })) },
  });
}
