// A file's content hash (BLAKE3, as hex), which an upload sends for the Server
// to check. On the web the host's worker computes it, off the page thread;
// natively ext/lumilio-hash does. That crate is linked on the desktops only,
// so it loads where it is used.
import { host, platform } from "nsh";
import { localFile, type PickedFile } from "./files";

/** Bytes hashed at a time: a few milliseconds each, so the app keeps drawing. */
const CHUNK = 4 * 1024 * 1024;

export async function hashFile(file: PickedFile): Promise<string> {
  if (platform.os === "web") return host.call<string>("files.hash", { id: file.id }, { timeout: 0 });
  const picked = localFile(file);
  if (!picked) throw new Error("unknown file");
  const { ContentHash } = await import("lumilio-hash");
  using hash = new ContentHash();
  for (let at = 0; at < picked.size; at += CHUNK) hash.update(new Uint8Array(await picked.slice(at, at + CHUNK).arrayBuffer()));
  return hash.finish();
}
