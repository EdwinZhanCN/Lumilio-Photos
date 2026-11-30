/**
 * Files from a drop, with folders opened. The drop's items are only readable
 * during the event, so the entries are taken synchronously and read afterwards.
 */

interface EntryLike {
  isFile: boolean;
  isDirectory: boolean;
  name: string;
}
interface FileEntryLike extends EntryLike {
  file: (resolve: (file: File) => void, reject: (error: unknown) => void) => void;
}
interface DirectoryEntryLike extends EntryLike {
  createReader: () => {
    readEntries: (
      resolve: (entries: EntryLike[]) => void,
      reject: (error: unknown) => void,
    ) => void;
  };
}

const readFile = (entry: FileEntryLike): Promise<File> =>
  new Promise((resolve, reject) => entry.file(resolve, reject));

async function readAll(entry: DirectoryEntryLike): Promise<EntryLike[]> {
  const reader = entry.createReader();
  const all: EntryLike[] = [];
  // readEntries returns at most a batch at a time; an empty batch is the end.
  for (;;) {
    const batch = await new Promise<EntryLike[]>((resolve, reject) =>
      reader.readEntries(resolve, reject),
    );
    if (batch.length === 0) return all;
    all.push(...batch);
  }
}

export async function filesFromEntries(entries: readonly EntryLike[]): Promise<File[]> {
  const files: File[] = [];
  for (const entry of entries) {
    if (entry.isFile) {
      files.push(await readFile(entry as FileEntryLike));
    } else if (entry.isDirectory) {
      files.push(...(await filesFromEntries(await readAll(entry as DirectoryEntryLike))));
    }
  }
  return files;
}

/** Every file in a drop, including those inside dropped folders. */
export async function filesFromDataTransfer(transfer: DataTransfer): Promise<File[]> {
  const items = Array.from(transfer.items ?? []).filter((item) => item.kind === "file");
  const entries = items.map((item) => item.webkitGetAsEntry?.() ?? null);
  const plain = Array.from(transfer.files ?? []);

  // Without the entry API (or for an item with no entry) the flat list is all there is.
  if (items.length === 0 || entries.some((entry) => entry === null)) return plain;
  return filesFromEntries(entries as EntryLike[]);
}

/** True while a drag carries files, as opposed to text or a link. */
export const dragHasFiles = (transfer: DataTransfer | null): boolean =>
  transfer !== null && Array.from(transfer.types ?? []).includes("Files");
