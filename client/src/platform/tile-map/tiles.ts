// The native map's tiles: fetched here rather than by <Image>, because the
// tile servers' rules need it (operations.osmfoundation.org/policies/tiles):
// a User-Agent that names the app, no Referer, the server's own cache
// headers kept on disk with conditional requests once they run out, and only
// what the map shows. `<cacheDir>/map/<region>/<z>/<x>/<y>.png` is a tile,
// the `.json` beside it when it runs out and what to ask with then.
import { appInfo } from "nsh";
import fs from "fs/promises";
import process from "process";
import { mod, type TileId } from "./projection";
import { TILES, type TileRegion } from "./shared";

const DAY = 24 * 60 * 60 * 1000;
/** What a tile without cache headers is kept for. */
const DEFAULT_LIFE = 7 * DAY;
const MAX_REQUESTS = 6;
/** About 150 MB: past it, the longest unused by the server's word go first. */
const MAX_TILES = 6000;

type Stored = { until: number; etag?: string; modified?: string };

export function tileUrl(region: TileRegion, { z, x, y }: TileId): string {
  const { url, subdomains } = TILES[region];
  const column = mod(x, 2 ** z);
  return url
    .replace("{s}", subdomains.length ? subdomains[(column + y) % subdomains.length] : "")
    .replace("{z}", String(z))
    .replace("{x}", String(column))
    .replace("{y}", String(y));
}

/** Until when an answer may be shown without asking again; `null`: it must not be stored. */
export function freshUntil(headers: { get(name: string): string | null }, now: number): number | null {
  const control = (headers.get("cache-control") ?? "").toLowerCase();
  if (/\bno-store\b/.test(control)) return null;
  if (/\bno-cache\b/.test(control)) return now;
  const life = /\bmax-age=(\d+)/.exec(control);
  if (life) return now + Math.max(0, Number(life[1]) - (Number(headers.get("age")) || 0)) * 1000;
  const expires = headers.get("expires");
  // An Expires that is no date (`0`) has run out.
  if (expires !== null) return Date.parse(expires) || now;
  return now + DEFAULT_LIFE;
}

let running = 0;
const waiting: (() => void)[] = [];
/** Runs `work` once fewer than MAX_REQUESTS run; a tile the map left meanwhile is not asked for. */
async function queued<T>(signal: AbortSignal, work: () => Promise<T>): Promise<T> {
  if (running >= MAX_REQUESTS) await new Promise<void>((resolve) => waiting.push(resolve));
  else running++;
  try {
    signal.throwIfAborted();
    return await work();
  } finally {
    const next = waiting.shift();
    if (next) next();
    else running--;
  }
}

const root = () => (process.cacheDir ? `${process.cacheDir}/map` : null);

async function readStored(path: string): Promise<Stored | null> {
  try {
    const stored = JSON.parse(await fs.readFile(`${path}.json`, "utf8"));
    return typeof stored?.until === "number" ? stored : null;
  } catch {
    return null;
  }
}

async function store(path: string, stored: Stored, bytes?: Uint8Array) {
  // The map works without its disk cache (a full disk, no cache directory).
  try {
    if (bytes) {
      await fs.mkdir(path.slice(0, path.lastIndexOf("/")), { recursive: true });
      await fs.writeFile(`${path}.png`, bytes);
    }
    await fs.writeFile(`${path}.json`, JSON.stringify(stored));
  } catch (error) {
    console.warn("map tile not stored", error);
  }
}

/** Asks the server for a tile, with what is stored of it; `null`: the stored one still holds. */
async function request(region: TileRegion, tile: TileId, path: string | null, stored: Stored | null, signal: AbortSignal): Promise<Uint8Array | null> {
  return queued(signal, async () => {
    const headers: Record<string, string> = { "User-Agent": `LumilioPhotos/${appInfo().version} (+https://github.com/EdwinZhanCN/Lumilio-Photos)` };
    if (stored?.etag) headers["If-None-Match"] = stored.etag;
    if (stored?.modified) headers["If-Modified-Since"] = stored.modified;
    const response = await fetch(tileUrl(region, tile), { headers, signal });
    const until = freshUntil(response.headers, Date.now());
    if (response.status === 304 && stored) {
      if (path) await store(path, { ...stored, until: until ?? Date.now() });
      return null;
    }
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    const bytes = await response.bytes();
    if (path && until !== null) {
      await store(path, { until, etag: response.headers.get("etag") ?? undefined, modified: response.headers.get("last-modified") ?? undefined }, bytes);
    }
    return bytes;
  });
}

/**
 * A tile as an `<Image>` source: the stored file, shown even when it has run
 * out (it is asked for again behind it, and shows from the next time on), or
 * the server's answer. A `blob:` source is the caller's to revoke.
 */
export async function loadTile(region: TileRegion, tile: TileId, signal: AbortSignal): Promise<string> {
  const dir = root();
  const path = dir && `${dir}/${region}/${tile.z}/${mod(tile.x, 2 ** tile.z)}/${tile.y}`;
  const stored = path ? await readStored(path) : null;
  if (path && stored) {
    // Offline, the stored tile stays.
    if (stored.until <= Date.now()) void request(region, tile, path, stored, signal).catch(() => null);
    return `${path}.png`;
  }
  const bytes = await request(region, tile, path, null, signal);
  return URL.createObjectURL(new Blob([bytes!], { type: "image/png" }));
}

/** Forgets a stored tile whose file does not show. */
export async function dropTile(src: string): Promise<void> {
  await fs.unlink(src.replace(/png$/, "json")).catch(() => null);
}

let pruned = false;
/** Once a run: keeps the disk cache under MAX_TILES, the tiles least recently answered for going first. */
export async function pruneTiles(limit = MAX_TILES): Promise<void> {
  const dir = root();
  if (!dir || pruned) return;
  pruned = true;
  const list = (path: string) => fs.readdir(path).catch(() => [] as string[]);
  const tiles: string[] = [];
  for (const region of await list(dir))
    for (const z of await list(`${dir}/${region}`))
      for (const x of await list(`${dir}/${region}/${z}`))
        for (const name of await list(`${dir}/${region}/${z}/${x}`)) if (name.endsWith(".json")) tiles.push(`${dir}/${region}/${z}/${x}/${name.slice(0, -5)}`);
  if (tiles.length <= limit) return;
  const answered: { path: string; at: number }[] = [];
  for (const path of tiles)
    answered.push({
      path,
      at: await fs.stat(`${path}.json`).then(
        (s) => s.mtimeMs,
        () => 0,
      ),
    });
  answered.sort((a, b) => a.at - b.at);
  for (const { path } of answered.slice(0, tiles.length - Math.floor(limit * 0.8))) {
    await fs.unlink(`${path}.json`).catch(() => null);
    await fs.unlink(`${path}.png`).catch(() => null);
  }
}
