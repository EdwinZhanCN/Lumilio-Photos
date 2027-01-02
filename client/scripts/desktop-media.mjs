// Proves that a packaged desktop app needs nothing installed beside it: signs
// in to the server it runs as the sandbox's administrator, uploads media and
// waits until every file is read, drawn and, for videos, made playable.
//
//   node client/scripts/desktop-media.mjs <origin> <profile of Lumilio-Assets> <asset>...
import { openAsBlob, readFileSync } from "node:fs";
import { basename, dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { account } from "./desktop-sandbox-account.mjs";

const [origin, profile, ...ids] = process.argv.slice(2);
const root = join(dirname(fileURLToPath(import.meta.url)), "../..");
const { revision } = JSON.parse(readFileSync(join(root, "assets.lock.json"), "utf8"));
// What e2e/scripts/assets-sync.ts fetched with --asset.
const media = join(root, ".cache/lumilio-assets", revision, `${profile}+selection`);
const catalog = JSON.parse(readFileSync(join(media, "assets.json"), "utf8")).assets;

const LIMIT_MS = 180_000;
let token;

async function request(path, init = {}) {
  const response = await fetch(origin + path, { ...init, headers: { ...init.headers, ...(token && { authorization: `Bearer ${token}` }) } });
  if (!response.ok) throw new Error(`${path}: ${response.status} ${await response.text()}`);
  return response;
}
const post = async (path, body) => (await request(path, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body) })).json();

async function find(name) {
  const { items } = await post("/api/v1/assets/list", { query: name, search_type: "filename", filter: {}, pagination: { limit: 1, offset: 0 }, stack_mode: "expanded" });
  return items?.[0]?.media_item?.primary_asset;
}

/** A grey BMP, which Lumilio-Assets has none of: 24 bits a pixel, 64 by 64. */
function bmp() {
  const bytes = Buffer.alloc(54 + 64 * 64 * 3, 0x80);
  bytes.fill(0, 0, 54).write("BM");
  for (const [offset, value] of [
    [2, bytes.length],
    [10, 54],
    [14, 40],
    [18, 64],
    [22, 64],
    [26, 1 | (24 << 16)],
  ])
    bytes.writeUInt32LE(value, offset);
  return new Blob([bytes]);
}

async function check(name, file) {
  const form = new FormData();
  form.append("file", file, name);
  await request("/api/v1/assets", { method: "POST", body: form });
  const end = Date.now() + LIMIT_MS;
  let asset;
  do {
    if (Date.now() > end) throw new Error(`${name}: not ready in time, ${JSON.stringify(asset ?? null)}`);
    await new Promise((resolve) => setTimeout(resolve, 500));
    asset = await find(name);
    if (asset?.status.state === "failed") throw new Error(`${name}: ${JSON.stringify(asset)}`);
  } while (asset?.status.state !== "completed");
  const at = `/api/v1/assets/${asset.asset_id}`;
  const views = { PHOTO: ["thumbnail"], VIDEO: ["thumbnail", "video/web"], AUDIO: ["audio/web"] }[asset.type];
  // What Studio exports these from.
  if (/\.(heic|avif|jxl)$/i.test(name)) views.push("export?format=png");
  for (const view of views) {
    const { size } = await (await request(`${at}/${view}`)).blob();
    if (size === 0) throw new Error(`${name}: an empty ${view}`);
  }
  // exiftool finds the camera in a raw file, ffprobe a duration.
  const read = /\.cr2$/i.test(name) ? (await (await request(`${at}/exif`)).json()).exif_raw.Make : asset.type === "PHOTO" || asset.duration > 0;
  if (!read) throw new Error(`${name}: nothing was read from it, ${JSON.stringify(asset)}`);
  console.log(`✓ ${name}: ${asset.type}`);
}

({ token } = await post("/api/v1/auth/login", account));
for (const id of ids) {
  const path = join(media, catalog.find((asset) => asset.id === id).path);
  await check(basename(path), await openAsBlob(path));
}
await check("grey.bmp", bmp());
