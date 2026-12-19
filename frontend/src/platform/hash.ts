// BLAKE3 content hashes, computed off the page thread (D11): in the web
// host's worker with the frozen web/ crate. Native hashing comes with the
// Rust core crate (Phase 4).
import { host, platform } from "nsh";
import type { PickedFile } from "./files";

export async function hashFile(file: PickedFile): Promise<string> {
  if (platform.os !== "web") throw new Error("hashing needs the web host or the native hash crate");
  return host.call<string>("files.hash", { id: file.id }, { timeout: 0 });
}
