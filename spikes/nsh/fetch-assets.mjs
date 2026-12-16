// Fetches pinned test media for probe runs on a host without git-lfs: the
// pinned revision's assets.json (checked against assets.lock.json's
// manifestSha256) and each requested asset's LFS content over HTTPS, each
// checked against its catalogued SHA-256. Files land where
// web/e2e/support/assets.ts's profileAsset reads them:
// .cache/lumilio-assets/<revision>/<profile>/{assets.json,profiles/<profile>.json,<path>}.
//
//   node fetch-assets.mjs <profile> <asset-id>...   (from spikes/nsh)
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";

const root = resolve("../..");
const lock = JSON.parse(readFileSync(join(root, "assets.lock.json"), "utf8"));
const slug = new URL(lock.repository).pathname.replace(/^\//, "").replace(/\.git$/, "");
const [profile, ...ids] = process.argv.slice(2);
if (!profile || ids.length === 0) throw new Error("usage: fetch-assets.mjs <profile> <asset-id>...");

const sha256 = (bytes) => createHash("sha256").update(bytes).digest("hex");
const raw = (path) => `https://raw.githubusercontent.com/${slug}/${lock.revision}/${path}`;
const media = (path) => `https://media.githubusercontent.com/media/${slug}/${lock.revision}/${path}`;
async function get(url) {
  const response = await fetch(url);
  if (!response.ok) throw new Error(`${url}: ${response.status}`);
  return Buffer.from(await response.arrayBuffer());
}

const profileRoot = join(root, ".cache/lumilio-assets", lock.revision, profile);
mkdirSync(join(profileRoot, "profiles"), { recursive: true });
const manifest = await get(raw("assets.json"));
if (sha256(manifest) !== lock.manifestSha256) throw new Error("assets.json does not match assets.lock.json's manifestSha256");
writeFileSync(join(profileRoot, "assets.json"), manifest);
writeFileSync(join(profileRoot, "profiles", `${profile}.json`), await get(raw(`profiles/${profile}.json`)));
const catalog = JSON.parse(manifest.toString("utf8"));
for (const id of ids) {
  const asset = catalog.assets.find((candidate) => candidate.id === id);
  if (!asset) throw new Error(`asset ${id} is not catalogued`);
  const target = join(profileRoot, asset.path);
  if (existsSync(target) && sha256(readFileSync(target)) === asset.sha256) continue;
  const bytes = await get(media(asset.path));
  if (sha256(bytes) !== asset.sha256) throw new Error(`SHA-256 mismatch for ${id}`);
  mkdirSync(dirname(target), { recursive: true });
  writeFileSync(target, bytes);
  console.log(`fetched ${id} (${bytes.length} bytes)`);
}
