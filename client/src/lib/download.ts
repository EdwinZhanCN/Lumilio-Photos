// Downloading the Server's files. The browser takes one over and shows how it
// goes; a desktop app asks where it goes, then shows that it is under way and
// how it went itself.
import { signal } from "nsh";
import { t } from "nsh/i18n";
import { browserDownloads, chooseDestination, downloadFetched, downloadLink, DownloadRefused, fileName, saveDownload, showInFolder, type DownloadRequest } from "../platform/download";
import { formatBytes } from "./format";
import { tn } from "./i18n";
import { session } from "./session";
import { progressToast, toast } from "./toast";

/** A file of the Server's. */
export interface ServerFile {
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
 * Downloads a file. Resolves with whether the browser has it now and the
 * caller says so: a desktop app has said how it went, or the user changed
 * their mind. Rejects when it failed.
 */
export async function downloadFile(file: ServerFile): Promise<boolean> {
  if (!browserDownloads) return save([file]);
  await downloadFetched(await file.request(), file.name);
  return true;
}

/** {@link downloadFile} for files whose URL is all the browser needs, which it then streams. */
export async function downloadLinks(files: ServerFile[]): Promise<boolean> {
  if (!browserDownloads) return save(files);
  for (const [index, file] of files.entries()) {
    // A browser drops downloads that start all at once.
    if (index > 0) await new Promise((resolve) => setTimeout(resolve, 300));
    await downloadLink((await file.request()).url, file.name);
  }
  return true;
}

async function save(files: ServerFile[]): Promise<false> {
  const destination = await chooseDestination(files.map((file) => file.name));
  if (!destination) return false;
  const control = new AbortController();
  const progress = signal("");
  const paths: string[] = [];
  const title = files.length === 1 ? t("download.saving", { name: files[0].name }) : tn("download.savingFiles", files.length);
  const end = progressToast(title, progress, () => control.abort());
  try {
    for (const [index, file] of files.entries()) {
      const path = await destination(index);
      progress.set("");
      await saveOne(file, path, {
        signal: control.signal,
        onProgress: (saved, total) => progress.set(total > 0 ? t("download.progress", { saved: formatBytes(saved, 1), total: formatBytes(total, 1) }) : formatBytes(saved, 1)),
      });
      paths.push(path);
    }
  } catch (error) {
    if (control.signal.aborted) return false;
    throw error;
  } finally {
    end();
  }
  saySaved(paths);
  return false;
}

/** Saves a file; a sign-in that ran out is renewed once, as for the session's own requests. */
async function saveOne(file: ServerFile, path: string, options: Parameters<typeof saveDownload>[2]): Promise<void> {
  try {
    await saveDownload(await file.request(), path, options);
  } catch (error) {
    if (!(error instanceof DownloadRefused && error.status === 401 && session.signedIn() && (await session.refresh()))) throw error;
    await saveDownload(await file.request(), path, options);
  }
}

/** Says that the files at `paths` are on this computer, and shows them on request (desktop). */
export function saySaved(paths: string[]): void {
  toast(paths.length === 1 ? t("download.saved", { name: fileName(paths[0]) }) : tn("download.savedFiles", paths.length), {
    tone: "success",
    action: { label: t("download.show"), onPress: () => void showInFolder(paths[0]).catch(() => toast(t("download.showFailed"), { tone: "danger" })) },
  });
}
