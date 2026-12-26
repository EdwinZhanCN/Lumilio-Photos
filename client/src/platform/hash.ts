// A file's content hash (BLAKE3, as hex), which an upload sends for the Server
// to check. On the web the host's worker computes it, off the page thread; in
// a desktop app ext/lumilio-files does, on another thread as well.
import { host, platform } from "nsh";
import type { PickedFile } from "./files";

/**
 * Hashes a file. In a desktop app the file may have been written since it was
 * picked: `file` then takes its new size and time, so what is sent after this
 * is what was hashed.
 */
export async function hashFile(file: PickedFile): Promise<string> {
  if (platform.os === "web") return host.call<string>("files.hash", { id: file.id }, { timeout: 0 });
  const { Files } = await import("lumilio-files");
  const { hash, size, modified } = await Files.hash(file.id);
  Object.assign(file, { size, modified });
  return hash;
}
