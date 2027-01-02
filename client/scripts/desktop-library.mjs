// The library of the sandbox app (`task desktop:sandbox`): every file of
// Lumilio-Assets' demo profile up to 10 MB, which is the whole pool but for its
// large videos, raw files and lossless music.
//
//   node client/scripts/desktop-library.mjs            fetches the files (needs git-lfs)
//   node client/scripts/desktop-library.mjs <origin>   also puts them into the library of a
//                                                      server that has the sandbox's administrator
import { openAsBlob, readFileSync } from "node:fs";
import { basename, dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { syncAssets } from "../../e2e/scripts/assets-sync.ts";
import { signIn } from "./desktop-sandbox-account.mjs";

const root = join(dirname(fileURLToPath(import.meta.url)), "../..");
const MAX_BYTES = 10_000_000;
// The access token of the sign-in lasts 15 minutes.
const LIMIT_MS = 12 * 60_000;
/** How many receipts the server answers for at once. */
const RECEIPTS = 100;

/** Fetches the files, or checks the ones it has, and says where they are. */
export async function fetchLibrary() {
  const { target } = await syncAssets({
    lockPath: join(root, "assets.lock.json"),
    cacheRoot: join(root, ".cache/lumilio-assets"),
    profileName: "demo",
    maxBytes: MAX_BYTES,
  });
  return target;
}

/** Uploads what `fetchLibrary` left in `directory` and waits until the server has processed it. */
export async function fillLibrary(origin, directory) {
  const end = Date.now() + LIMIT_MS;
  const read = (path) => JSON.parse(readFileSync(join(directory, path), "utf8"));
  const catalog = new Map(read("assets.json").assets.map((asset) => [asset.id, asset]));
  const assets = read(".lumilio-assets-sync.json").assets.map((id) => catalog.get(id));
  const { request, post } = await signIn(origin);
  const get = async (path) => (await request(path)).json();

  async function until(what, check) {
    for (let left = await check(); left > 0; left = await check()) {
      if (Date.now() > end) throw new Error(`timed out with ${left} files ${what}`);
      console.log(`  ${left} files ${what}`);
      await new Promise((resolve) => setTimeout(resolve, 2000));
    }
  }

  const receipts = new Set();
  const queue = [...assets];
  const upload = async () => {
    for (let asset = queue.shift(); asset; asset = queue.shift()) {
      const form = new FormData();
      form.append("file", await openAsBlob(join(directory, asset.path)), basename(asset.path));
      const { receipt_id } = await (await request("/api/v1/assets", { method: "POST", body: form })).json();
      receipts.add(receipt_id);
    }
  };
  console.log(`Importing ${assets.length} files of Lumilio-Assets`);
  await Promise.all([upload(), upload(), upload(), upload()]);
  await until("to import", async () => {
    const waiting = [...receipts];
    for (let at = 0; at < waiting.length; at += RECEIPTS) {
      const { operations } = await get(`/api/v1/assets/batch/operations?receipt_ids=${waiting.slice(at, at + RECEIPTS).join(",")}`);
      for (const { receipt_id, terminal, success, ...operation } of operations) {
        if (!terminal) continue;
        if (!success) throw new Error(`not imported: ${JSON.stringify(operation)}`);
        receipts.delete(receipt_id);
      }
    }
    return receipts.size;
  });
  await until("to process", async () => (await get("/api/v1/processing")).waiting);
  const { failed } = await get("/api/v1/processing");
  if (failed > 0) throw new Error(`${failed} files failed: see Settings, Processing`);

  // Bandcamp's files name no release, so the server groups none of them.
  const { items: tracks } = await get("/api/v1/music/tracks?limit=200");
  const albums = new Map();
  for (const { path, expected, source } of assets) {
    if (!source.albumUrl) continue;
    const track = tracks.find(({ original_filename, album_title }) => original_filename === basename(path) && album_title === expected.album);
    if (!track) throw new Error(`no music track: ${path}`);
    let album = albums.get(source.albumUrl);
    if (!album) {
      album = await post("/api/v1/music/albums", { title: expected.album, artist_names: [expected.albumArtist ?? expected.artist] });
      albums.set(source.albumUrl, album);
    }
    await request(`/api/v1/music/tracks/${track.track_id}/album`, {
      method: "PUT",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ album_id: album.album_id, revision: track.revision }),
    });
  }
  console.log(`The library has ${assets.length} files and ${albums.size} music albums`);
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const [origin] = process.argv.slice(2);
  const directory = await fetchLibrary();
  if (origin) await fillLibrary(origin, directory);
}
