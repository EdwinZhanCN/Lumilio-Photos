/**
 * The contract of the map of meaning.
 *
 * Today the Server exposes none of the map layers (positions, regions, colours,
 * thumbnail atlases, neighbours, the waiting list, the finished-inference feed,
 * a node's rate), so `useLumenMap` answers `{ status: "unavailable" }`. These
 * types are what the page needs from the Server, written once so that the
 * backend work is a matter of filling them in and the frontend flow does not
 * change. The fixture generator and the tests feed the same types.
 *
 * Coordinates live in a unit square: x and y are in `[0, 1]`, stable between
 * visits, and a new asset is placed from its nearest neighbours so the map does
 * not reshuffle. The engine clamps anything outside `[-0.5, 1.5]`.
 */

/** The Lumen capabilities that report indexing coverage. */
export type LumenCapability = "semantic" | "video_semantic" | "face" | "ocr" | "bioclip";

/** A picture for one asset: its own thumbnail, or one tile of a thumbnail atlas. */
export interface LumenThumbnail {
  /** Image URL: one thumbnail, or an atlas that holds many. */
  url: string;
  /** Source rectangle inside an atlas, in image pixels; `null` when `url` is one thumbnail. */
  rect: { x: number; y: number; w: number; h: number } | null;
}

/** An asset Image Semantic Analysis has read, with its place on the map. */
export interface LumenMapAsset {
  id: string;
  x: number;
  y: number;
  /** Average colour of the picture, `#rrggbb`. */
  color: string;
  thumbnail: LumenThumbnail | null;
  /** The deepest region the asset belongs to; `null` for an asset in no region. */
  regionId: string | null;
}

/** An asset not read yet: it waits along the bottom edge in its own colour. */
export interface LumenWaitingAsset {
  id: string;
  /** Average colour of the picture, `#rrggbb`, computed at ingest. */
  color: string;
  thumbnail: LumenThumbnail | null;
}

/** A cluster of the collection. Names come from the Server and may be absent. */
export interface LumenRegion {
  id: string;
  /** `null` for a top-level region. */
  parentId: string | null;
  /** 0 is a top-level region; children are 1 and 2. */
  level: 0 | 1 | 2;
  /** `null` when no name cleared the score threshold: an unnamed region stays unnamed. */
  name: string | null;
  /** The person hid this region's name. The override follows the cluster. */
  hidden: boolean;
  centroid: { x: number; y: number };
  extent: { minX: number; minY: number; maxX: number; maxY: number };
  /** Assets in the region, children included. */
  count: number;
}

/** What Lumen found in one asset. A zero or an absence is quiet. */
export interface LumenAssetDetail {
  id: string;
  name: string;
  faces: number;
  /** Recognised text, shortened by the Server; `null` when none. */
  text: string | null;
  species: readonly string[];
}

/** A feed of finished inferences scoped to the viewer. */
export interface LumenArrivalFeed {
  /** Each call delivers the assets that were just understood, with their places. */
  subscribe(listener: (arrived: readonly LumenMapAsset[]) => void): () => void;
}

/** Corrections the person can make to the names; they persist on the Server. */
export interface LumenRegionActions {
  /** `null` restores the Server's own name. */
  rename(regionId: string, name: string | null): Promise<void>;
  setHidden(regionId: string, hidden: boolean): Promise<void>;
}

/**
 * Everything about the assets themselves. The identity of this object stays the
 * same across polls: the page resets the map when it changes, and not when only
 * the regions (names, hidden flags) do.
 */
export interface LumenMapData {
  /** Understood assets, positioned. */
  assets: readonly LumenMapAsset[];
  /** Assets not yet read, in the order they will be read. */
  waiting: readonly LumenWaitingAsset[];
  /** Up to five nearest neighbours of an asset, nearest first. */
  neighbours(assetId: string): readonly string[];
  /** `null` while the Server has nothing about the asset. */
  detail(assetId: string): LumenAssetDetail | null;
  arrivals: LumenArrivalFeed;
  regionActions: LumenRegionActions;
}

export type LumenMapState =
  /** The Server serves no map layers (today's state). */
  | { status: "unavailable" }
  | { status: "ready"; data: LumenMapData; regions: readonly LumenRegion[] };

/** Coverage of one capability, as the indexing stats report it. */
export interface LumenCoverage {
  capability: LumenCapability;
  understood: number;
  total: number;
}

/** A Lumen node as the runtime reports it, with the rate the Server does not report yet. */
export interface LumenNodeFact {
  id: string;
  verdict: "unavailable" | "connecting" | "pending" | "incompatible" | "active";
  capabilities: readonly LumenCapability[];
  /** Assets finished per minute; `null` while the Server reports no rate. */
  ratePerMinute: number | null;
  errorCode: string | null;
}

export type LumenFactStatus = "loading" | "error" | "ready";

/** The facts the docked panel and the status sentence read. */
export interface LumenFacts {
  coverage: { status: LumenFactStatus; items: readonly LumenCoverage[]; reindexJobs: number };
  nodes: { status: LumenFactStatus; items: readonly LumenNodeFact[]; discoveryDegraded: boolean };
}

export const UNAVAILABLE_MAP: LumenMapState = { status: "unavailable" };

/** Subject chips: named, visible top-level regions, the largest first. */
export function subjectRegions(regions: readonly LumenRegion[], limit = 9): LumenRegion[] {
  return regions
    .filter((region) => region.level === 0 && region.name && !region.hidden)
    .sort((a, b) => b.count - a.count || a.id.localeCompare(b.id))
    .slice(0, limit);
}

/** The regions `seeds` name and all their descendants. */
export function withDescendants(
  regions: readonly LumenRegion[],
  seeds: Iterable<string>,
): Set<string> {
  const lit = new Set(seeds);
  let grew = lit.size > 0;
  while (grew) {
    grew = false;
    for (const region of regions) {
      if (lit.has(region.id) || !region.parentId) continue;
      if (lit.has(region.parentId)) {
        lit.add(region.id);
        grew = true;
      }
    }
  }
  return lit;
}

/** Ids of the regions a search matches: by name, case-insensitive, descendants included. */
export function regionsMatching(regions: readonly LumenRegion[], query: string): Set<string> {
  const needle = query.trim().toLocaleLowerCase();
  if (!needle) return new Set();
  const matched = regions
    .filter(
      (region) => region.name && !region.hidden && region.name.toLocaleLowerCase().includes(needle),
    )
    .map((region) => region.id);
  return withDescendants(regions, matched);
}
