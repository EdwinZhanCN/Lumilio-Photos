import type {
  LumenAssetDetail,
  LumenMapAsset,
  LumenRegion,
  LumenThumbnail,
  LumenWaitingAsset,
} from "../../../model/lumenMap";
import { nearestByPosition } from "../engine/neighbours";
import { QuadTree, type PointStore } from "../engine/quadtree";

/**
 * A deterministic stand-in for the Server's map layers, used only by tests and
 * by the development preview. It never ships to a viewer: nothing here is
 * imported from a production path.
 */
export interface FixtureOptions {
  seed?: number;
  /** Assets in the collection, understood or waiting. */
  total?: number;
  /** How many of them are not yet read. */
  waiting?: number;
  /** Tile size of the thumbnail atlas, in pixels. */
  tile?: number;
  atlasUrl?: string;
  atlasColumns?: number;
}

export interface Fixture {
  /** Understood at the start, positioned. */
  placed: LumenMapAsset[];
  /** Not yet read, in reading order. */
  waiting: LumenWaitingAsset[];
  /** What each waiting asset becomes when it is read, same order as `waiting`. */
  future: LumenMapAsset[];
  regions: LumenRegion[];
  neighbours: Map<string, string[]>;
  details: Map<string, LumenAssetDetail>;
  total: number;
  tile: number;
  atlasColumns: number;
}

/** A small seedable PRNG, so a fixture is the same on every run. */
export function mulberry32(seed: number): () => number {
  let state = seed >>> 0;
  return () => {
    state = (state + 0x6d2b79f5) >>> 0;
    let t = state;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

function gaussian(random: () => number): number {
  const u = Math.max(random(), 1e-9);
  return Math.sqrt(-2 * Math.log(u)) * Math.cos(2 * Math.PI * random());
}

function hslToHex(h: number, s: number, l: number): string {
  const a = s * Math.min(l, 1 - l);
  const channel = (n: number) => {
    const k = (n + h / 30) % 12;
    const value = l - a * Math.max(-1, Math.min(k - 3, 9 - k, 1));
    return Math.round(255 * value)
      .toString(16)
      .padStart(2, "0");
  };
  return `#${channel(0)}${channel(8)}${channel(4)}`;
}

interface Cluster {
  name: string;
  at: [number, number];
  hue: number;
  share: number;
  children: string[];
}

const CLUSTERS: Cluster[] = [
  { name: "Mountains", at: [0.22, 0.3], hue: 205, share: 32, children: ["Alpine", "Lakes"] },
  { name: "Street", at: [0.52, 0.22], hue: 30, share: 29, children: ["Markets", "Rooftops"] },
  { name: "Portraits", at: [0.79, 0.4], hue: 350, share: 27, children: ["Groups", "Selfies"] },
  { name: "Documents", at: [0.3, 0.7], hue: 45, share: 24, children: ["Receipts", "Letters"] },
  { name: "Beach", at: [0.66, 0.72], hue: 175, share: 21, children: ["Dunes", "Harbours"] },
];

const SPECIES = ["Larus argentatus", "Pica pica", "Cyanistes caeruleus", "Sciurus vulgaris"];
const TEXTS = ["Opening hours", "Invoice 2291", "Platform 4", "Fish and chips"];

/**
 * Push assets that sit too close apart, a few passes, so tiles overlap less.
 * Quadratic, so it is skipped for a large collection.
 */
function relax(points: { x: number; y: number }[], passes: number): void {
  const minimum = 0.55 / Math.sqrt(Math.max(points.length, 16));
  for (let pass = 0; pass < passes; pass += 1) {
    for (let i = 0; i < points.length; i += 1) {
      for (let j = i + 1; j < points.length; j += 1) {
        const dx = points[j].x - points[i].x;
        const dy = points[j].y - points[i].y;
        const d = Math.hypot(dx, dy);
        if (d >= minimum || d === 0) continue;
        const push = ((minimum - d) / 2) * 0.6;
        const ux = dx / d;
        const uy = dy / d;
        points[i].x = Math.min(0.97, Math.max(0.03, points[i].x - ux * push));
        points[i].y = Math.min(0.97, Math.max(0.03, points[i].y - uy * push));
        points[j].x = Math.min(0.97, Math.max(0.03, points[j].x + ux * push));
        points[j].y = Math.min(0.97, Math.max(0.03, points[j].y + uy * push));
      }
    }
  }
}

/** Build the fixture. Equal options give an equal fixture. */
export function generateFixture(options: FixtureOptions = {}): Fixture {
  const total = options.total ?? 133;
  const waitingCount = Math.min(options.waiting ?? 29, total);
  const tile = options.tile ?? 64;
  const columns = options.atlasColumns ?? 16;
  const atlasUrl = options.atlasUrl ?? "fixture://atlas";
  const random = mulberry32(options.seed ?? 7);

  // Share the collection across the clusters.
  const shareTotal = CLUSTERS.reduce((sum, cluster) => sum + cluster.share, 0);
  const sizes = CLUSTERS.map((cluster) => Math.floor((cluster.share / shareTotal) * total));
  for (let i = 0; sizes.reduce((a, b) => a + b, 0) < total; i = (i + 1) % sizes.length)
    sizes[i] += 1;
  const waitingSizes = CLUSTERS.map((cluster) =>
    Math.floor((cluster.share / shareTotal) * waitingCount),
  );
  for (
    let i = 0;
    waitingSizes.reduce((a, b) => a + b, 0) < waitingCount;
    i = (i + 1) % sizes.length
  ) {
    waitingSizes[i] += 1;
  }

  const spread = total > 2000 ? 0.085 : 0.065;
  interface Raw {
    x: number;
    y: number;
    cluster: number;
    color: string;
  }
  const raws: Raw[] = [];
  CLUSTERS.forEach((cluster, c) => {
    for (let k = 0; k < sizes[c]; k += 1) {
      const x = Math.min(0.97, Math.max(0.03, cluster.at[0] + gaussian(random) * spread));
      const y = Math.min(0.97, Math.max(0.03, cluster.at[1] + gaussian(random) * spread));
      const hue = (cluster.hue + gaussian(random) * 14 + 360) % 360;
      const color = hslToHex(hue, 0.28 + random() * 0.3, 0.32 + random() * 0.34);
      raws.push({ x, y, cluster: c, color });
    }
  });

  relax(raws, total > 2500 ? 0 : 14);

  // Which of them wait: the last `waitingSizes[c]` of each cluster.
  const isWaiting = Array.from({ length: raws.length }, () => false);
  let offset = 0;
  CLUSTERS.forEach((_, c) => {
    for (let k = 0; k < waitingSizes[c]; k += 1) isWaiting[offset + sizes[c] - 1 - k] = true;
    offset += sizes[c];
  });

  const ids = raws.map((_, i) => `fx-${String(i + 1).padStart(5, "0")}`);
  const thumbnail = (i: number): LumenThumbnail => ({
    url: atlasUrl,
    rect: { x: (i % columns) * tile, y: Math.floor(i / columns) * tile, w: tile, h: tile },
  });

  // Regions: the clusters, and (for a larger collection) two children each.
  const regions: LumenRegion[] = [];
  const regionOfAsset = Array.from<string>({ length: raws.length });
  const withChildren = total >= 400;
  CLUSTERS.forEach((cluster, c) => {
    const members = raws.map((raw, i) => ({ raw, i })).filter(({ raw }) => raw.cluster === c);
    const bounds = (list: typeof members) => ({
      minX: Math.min(...list.map(({ raw }) => raw.x)),
      minY: Math.min(...list.map(({ raw }) => raw.y)),
      maxX: Math.max(...list.map(({ raw }) => raw.x)),
      maxY: Math.max(...list.map(({ raw }) => raw.y)),
    });
    const centroid = (list: typeof members) => ({
      x: list.reduce((sum, { raw }) => sum + raw.x, 0) / list.length,
      y: list.reduce((sum, { raw }) => sum + raw.y, 0) / list.length,
    });
    const id = `region-${c + 1}`;
    regions.push({
      id,
      parentId: null,
      level: 0,
      name: cluster.name,
      hidden: false,
      centroid: centroid(members),
      extent: bounds(members),
      count: members.length,
    });
    for (const { i } of members) regionOfAsset[i] = id;
    if (!withChildren) return;
    const sorted = [...members].sort((a, b) => a.raw.x - b.raw.x);
    const half = Math.floor(sorted.length / 2);
    [sorted.slice(0, half), sorted.slice(half)].forEach((part, p) => {
      const childId = `${id}-${p + 1}`;
      regions.push({
        id: childId,
        parentId: id,
        level: 1,
        name: cluster.children[p],
        hidden: false,
        centroid: centroid(part),
        extent: bounds(part),
        count: part.length,
      });
      for (const { i } of part) regionOfAsset[i] = childId;
    });
  });

  const asset = (i: number): LumenMapAsset => ({
    id: ids[i],
    x: raws[i].x,
    y: raws[i].y,
    color: raws[i].color,
    thumbnail: thumbnail(i),
    regionId: regionOfAsset[i],
  });
  const placed: LumenMapAsset[] = [];
  const waiting: LumenWaitingAsset[] = [];
  const future: LumenMapAsset[] = [];
  raws.forEach((raw, i) => {
    if (!isWaiting[i]) {
      placed.push(asset(i));
      return;
    }
    waiting.push({ id: ids[i], color: raw.color, thumbnail: thumbnail(i) });
    future.push(asset(i));
  });
  // Reading order: interleave the clusters so arrivals land all over the map.
  const order = future.map((_, k) => k).sort((a, b) => ((a * 7919) % 101) - ((b * 7919) % 101));
  const waitingOrdered = order.map((k) => waiting[k]);
  const futureOrdered = order.map((k) => future[k]);

  // Neighbours by position over every asset, so they stay valid once all are read.
  const store: PointStore = { xs: [], ys: [], rs: [], gs: [], bs: [] };
  raws.forEach((raw) => {
    store.xs.push(raw.x);
    store.ys.push(raw.y);
    store.rs.push(0);
    store.gs.push(0);
    store.bs.push(0);
  });
  const tree = new QuadTree(store);
  for (let i = 0; i < raws.length; i += 1) tree.insert(i);
  const neighbours = new Map<string, string[]>();
  const details = new Map<string, LumenAssetDetail>();
  for (let i = 0; i < raws.length; i += 1) {
    neighbours.set(
      ids[i],
      nearestByPosition(tree, store, i).map((n) => ids[n]),
    );
    const cluster = CLUSTERS[raws[i].cluster].name;
    details.set(ids[i], {
      id: ids[i],
      name: `Fixture ${String(i + 1).padStart(5, "0")}.jpg`,
      faces: cluster === "Portraits" ? 1 + (i % 3) : 0,
      text: cluster === "Documents" || cluster === "Street" ? TEXTS[i % TEXTS.length] : null,
      species: cluster === "Beach" && i % 2 === 0 ? [SPECIES[i % SPECIES.length]] : [],
    });
  }

  return {
    placed,
    waiting: waitingOrdered,
    future: futureOrdered,
    regions,
    neighbours,
    details,
    total,
    tile,
    atlasColumns: columns,
  };
}

/** Positions only, for exercising level of detail at 100,000 assets without building a fixture. */
export function scatterPositions(count: number, seed = 3): { xs: number[]; ys: number[] } {
  const random = mulberry32(seed);
  const xs: number[] = [];
  const ys: number[] = [];
  const centres = CLUSTERS.map((cluster) => cluster.at);
  for (let i = 0; i < count; i += 1) {
    const centre = centres[i % centres.length];
    xs.push(Math.min(0.99, Math.max(0.01, centre[0] + gaussian(random) * 0.09)));
    ys.push(Math.min(0.99, Math.max(0.01, centre[1] + gaussian(random) * 0.09)));
  }
  return { xs, ys };
}
