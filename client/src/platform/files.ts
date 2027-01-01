// Files the user gives the app (D10). On the web the host keeps the File
// objects (multi-GB files and folders, which nsh's Picker caps at 100 files
// and 512 MiB, S7) and the app holds ids. In a desktop app they are paths,
// which ext/lumilio-files finds, hashes and sends, so a file is never in the
// app's memory. That crate is linked on the desktops only, so it loads where
// it is used.
import { host, platform } from "nsh";
import type { ViewProps } from "nsh";

export interface PickedFile {
  /** The host's handle (web) or the file's path. */
  id: string;
  name: string;
  /** Path inside a picked or dropped folder, else the name. */
  path: string;
  size: number;
  type: string;
  /** When it was last written (native): one written since is not sent. */
  modified?: number;
}

const web = () => platform.os === "web";

/**
 * Asks for files, or for a folder's files. `accept` is an `<input>`'s, whose
 * extensions a system dialog offers under the name `kind`.
 */
export async function pickFiles(from: "files" | "folder" = "files", accept = "", kind = ""): Promise<PickedFile[]> {
  if (web()) return (await host.call<{ files: PickedFile[] }>("files.pick", { kind: from, accept }, { timeout: 0 })).files;
  const { Files } = await import("lumilio-files");
  const extensions = accept.split(",").filter((type) => type.startsWith("."));
  return (from === "folder" ? await Files.chooseFolder() : await Files.choose(extensions, kind)).map(picked);
}

const picked = (file: { path: string; name: string; relativePath: string; size: number; modified: number }): PickedFile => ({
  id: file.path,
  name: file.name,
  path: file.relativePath,
  size: file.size,
  // The Server goes by the name's extension.
  type: "",
  modified: file.modified,
});

/** Files dropped anywhere on the page (web): folders arrive walked, with paths. */
export function onFilesDropped(listener: (files: PickedFile[]) => void): () => void {
  if (!web()) return () => {};
  return host.on<{ files: PickedFile[] }>("files.dropped", ({ files }) => listener(files));
}

/**
 * What makes a view take files dropped on it in a desktop app, folders walked
 * as well; nothing on the web, where the whole page does. `null`: what was
 * dropped is no file on this computer (a link, a picture out of a browser).
 */
export function fileDropTarget(listener: (files: Promise<PickedFile[]> | null) => void): Pick<ViewProps, "onFileDrop"> {
  if (web()) return {};
  const find = async (uris: string[]) => (await (await import("lumilio-files")).Files.at(uris)).map(picked);
  return { onFileDrop: ({ uris }) => listener(uris.length > 0 ? find(uris) : null) };
}

/** The files at `paths`, which the system opened a desktop app with. */
export async function openedFiles(paths: string[]): Promise<PickedFile[]> {
  return (await (await import("lumilio-files")).Files.open(paths)).map(picked);
}

/** Lets the host forget files the app no longer needs. */
export async function releaseFiles(files: PickedFile[]): Promise<void> {
  if (web()) await host.call("files.release", { ids: files.map((file) => file.id) });
}
