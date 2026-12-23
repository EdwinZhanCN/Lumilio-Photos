// What every map draws alike, whatever draws it: the region's tiles, the
// WGS-84 and GCJ-02 conversion, how photographs cluster and what a picked
// marker reports. The native map (TileMap.tsx) imports it; the web host's
// (host/src/map.js) gets it compiled in by scripts/gen-map-lib.mjs, so this
// file imports nothing.

export type TileRegion = "china" | "other";
export type TileSource = {
  url: string;
  subdomains: string[];
  maxZoom: number;
  /** Always on the map: `name` links to `href`; `suffix` follows it. */
  attribution: { name: string; suffix: string; href: string };
};

export const TILE_SIZE = 256;
export const TILES: Record<TileRegion, TileSource> = {
  china: {
    url: "https://webrd0{s}.is.autonavi.com/appmaptile?lang=zh_cn&size=1&scale=1&style=8&x={x}&y={y}&z={z}",
    subdomains: ["1", "2", "3", "4"],
    maxZoom: 18,
    attribution: { name: "高德地图", suffix: "", href: "https://ditu.amap.com/" },
  },
  // OpenStreetMap's own address (its a/b/c subdomains are retired).
  other: {
    url: "https://tile.openstreetmap.org/{z}/{x}/{y}.png",
    subdomains: [],
    maxZoom: 19,
    attribution: { name: "OpenStreetMap", suffix: " contributors", href: "https://www.openstreetmap.org/copyright" },
  },
};

export type Position = [lat: number, lng: number];

const A = 6378245.0;
const EE = 0.0066934216229659;
const outOfChina = (lat: number, lng: number) => lng < 72.004 || lng > 137.8347 || lat < 0.8293 || lat > 55.8271;
function transformLat(x: number, y: number) {
  let r = -100 + 2 * x + 3 * y + 0.2 * y * y + 0.1 * x * y + 0.2 * Math.sqrt(Math.abs(x));
  r += ((20 * Math.sin(6 * x * Math.PI) + 20 * Math.sin(2 * x * Math.PI)) * 2) / 3;
  r += ((20 * Math.sin(y * Math.PI) + 40 * Math.sin((y / 3) * Math.PI)) * 2) / 3;
  r += ((160 * Math.sin((y / 12) * Math.PI) + 320 * Math.sin((y * Math.PI) / 30)) * 2) / 3;
  return r;
}
function transformLng(x: number, y: number) {
  let r = 300 + x + 2 * y + 0.1 * x * x + 0.1 * x * y + 0.1 * Math.sqrt(Math.abs(x));
  r += ((20 * Math.sin(6 * x * Math.PI) + 20 * Math.sin(2 * x * Math.PI)) * 2) / 3;
  r += ((20 * Math.sin(x * Math.PI) + 40 * Math.sin((x / 3) * Math.PI)) * 2) / 3;
  r += ((150 * Math.sin((x / 12) * Math.PI) + 300 * Math.sin((x / 30) * Math.PI)) * 2) / 3;
  return r;
}

/** WGS-84 to GCJ-02, which Gaode's tiles are drawn in. */
export function toGcj(lat: number, lng: number): Position {
  if (outOfChina(lat, lng)) return [lat, lng];
  let dLat = transformLat(lng - 105, lat - 35);
  let dLng = transformLng(lng - 105, lat - 35);
  const rad = (lat / 180) * Math.PI;
  const magic = 1 - EE * Math.sin(rad) * Math.sin(rad);
  const sqrt = Math.sqrt(magic);
  dLat = (dLat * 180) / (((A * (1 - EE)) / (magic * sqrt)) * Math.PI);
  dLng = (dLng * 180) / ((A / sqrt) * Math.cos(rad) * Math.PI);
  return [lat + dLat, lng + dLng];
}

/** GCJ-02 to WGS-84. */
export function fromGcj(lat: number, lng: number): Position {
  if (outOfChina(lat, lng)) return [lat, lng];
  const [gLat, gLng] = toGcj(lat, lng);
  return [lat - (gLat - lat), lng - (gLng - lng)];
}

/** Where a map without photographs, a view or a centre starts, in the map's own coordinates. */
export const startPosition = (region: TileRegion): Position => (region === "china" ? [39.9042, 116.4074] : [51.505, -0.09]);

/** Supercluster's options for a source: single photographs at its last zoom. */
export const clusterOptions = (source: TileSource) => ({ radius: 64, minPoints: 2, minZoom: 0, maxZoom: Math.max(0, source.maxZoom - 1) });

/** A marker's side: a cluster's grows with its photographs; `single` is the viewer's one photograph. */
export const markerSize = (count: number, single = false) => (single ? 48 : count === 1 ? 40 : count < 100 ? 44 : 52);

/** A marker's name: how many photographs it stands for. */
export const markerLabel = (count: number, labels: { one: string; other: string }) => (count === 1 ? labels.one : labels.other).replace("{count}", count.toLocaleString());

/** The box around the photographs a marker stands for. */
export function photoBox(photos: Iterable<{ lat: number; lng: number }>) {
  const box = { south: Infinity, west: Infinity, north: -Infinity, east: -Infinity };
  for (const { lat, lng } of photos) {
    box.south = Math.min(box.south, lat);
    box.north = Math.max(box.north, lat);
    box.west = Math.min(box.west, lng);
    box.east = Math.max(box.east, lng);
  }
  return box;
}
