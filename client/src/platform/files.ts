// Files the user gives the app (D10). On the web the host keeps the File
// objects (multi-GB files and folders, which nsh's Picker caps at 100 files
// and 512 MiB, S7) and the app holds ids. Elsewhere the system picker.
import { host, Picker, platform } from "nsh";

export interface PickedFile {
  /** The host's handle (web) or a local one. */
  id: string;
  name: string;
  /** Path inside a picked or dropped folder, else the name. */
  path: string;
  size: number;
  type: string;
}

const web = () => platform.os === "web";
const local = new Map<string, File>();
let next = 0;

export async function pickFiles(kind: "files" | "folder" = "files", accept = ""): Promise<PickedFile[]> {
  if (web()) return (await host.call<{ files: PickedFile[] }>("files.pick", { kind, accept }, { timeout: 0 })).files;
  const picked = await Picker.pickFiles({ multiple: true });
  return picked.flatMap((item) => {
    if (!item.file) return [];
    const id = `local${++next}`;
    local.set(id, item.file);
    return [{ id, name: item.name, path: item.name, size: item.size, type: item.type }];
  });
}

/** Files dropped anywhere on the page (web): folders arrive walked, with paths. */
export function onFilesDropped(listener: (files: PickedFile[]) => void): () => void {
  if (!web()) return () => {};
  return host.on<{ files: PickedFile[] }>("files.dropped", ({ files }) => listener(files));
}

/** Lets the host forget files the app no longer needs. */
export async function releaseFiles(files: PickedFile[]): Promise<void> {
  const ids = files.map((file) => file.id);
  ids.forEach((id) => local.delete(id));
  if (web()) await host.call("files.release", { ids });
}

/** A local file's bytes (native picks only). */
export function localFile(file: PickedFile): File | undefined {
  return local.get(file.id);
}
