// The map's own reads: the whole of it once per revision and once the library
// changed, otherwise only what joined it, and the assets Lumi has still to read.
import { batch, signal, untracked } from "nsh";
import type { components } from "lumilio-api";
import { refreshMediaToken } from "../../lib/assets";
import { libraryVersion } from "../../lib/libraryVersion";
import { api } from "../../lib/session";
import { poll } from "../monitor/poll";
import type { RegionDTO } from "./regions";
import { MAX_WAITING, Points } from "./scene";

type Schemas = components["schemas"];
export type Arrival = Schemas["LumenArrivalDTO"];
export type Waiting = Schemas["LumenWaitingDTO"];
/** Names a region, or hides its name. */
export type Correct = (id: string, change: Schemas["UpdateLumenRegionRequestDTO"]) => Promise<void>;

/** `none`: Lumi has not read enough for a map. */
export type MapStatus = "loading" | "error" | "none" | "ready";

/** The regions read last, on whichever page. */
const known = signal<RegionDTO[]>([]);

/**
 * The region `id` names, for a page without the map: null when the map has
 * none such (any more), undefined until it is read or when it cannot be.
 */
export function readRegion(id: string): () => RegionDTO | null | undefined {
  const asked = signal(false);
  const find = () => known().find((region) => region.id === id);
  if (!untracked(find))
    void api.GET("/api/v1/lumen/map", {}).then(
      ({ data }) => {
        if (!data) return;
        known.set(data.regions);
        asked.set(true);
      },
      () => undefined,
    );
  return () => find() ?? (asked() ? null : undefined);
}

/** Reads the map for as long as the calling component lives. */
export function readMeaningMap() {
  const status = signal<MapStatus>("loading");
  /** Null until the first read. */
  const points = signal<Points | null>(null);
  const regions = signal<RegionDTO[]>([]);
  const arrived = signal<Arrival[]>([]);
  const waiting = signal<Waiting>({ total: 0, assets: [] });
  /** How many of the person's own assets the map holds, and how many wait; null until both are known. */
  const placed = signal(0);
  const unread = signal<number | null>(null);
  // An asset read again arrives again.
  let onMap = new Set<string>();
  let revision = 0;
  /** The library the map was read of: no arrival tells of an asset that left it. */
  let seen = -1;
  let cursor = 0;

  async function readMap() {
    const now = untracked(libraryVersion);
    const { data } = await api.GET("/api/v1/lumen/map", {}).catch(() => ({ data: undefined }));
    if (!data) {
      if (!untracked(points)) status.set("error");
      return;
    }
    if (untracked(points) && data.revision === revision && seen === now) return;
    seen = now;
    ({ revision, cursor } = data);
    // The assets' regions are indices into the regions: neither is right without the other.
    batch(() => {
      regions.set(data.regions);
      known.set(data.regions);
      points.set(new Points(data.assets));
      onMap = new Set(data.assets.ids);
      placed.set(onMap.size);
      status.set(revision ? "ready" : "none");
    });
  }
  poll(5_000, async () => {
    // The pictures' addresses carry it, and a page may be open for longer than it lasts.
    await refreshMediaToken();
    if (!revision || seen !== untracked(libraryVersion)) return readMap();
    const { data } = await api.GET("/api/v1/lumen/map/arrivals", { params: { query: { revision, after: cursor } } });
    if (!data) return;
    if (data.revision !== revision) return readMap();
    cursor = data.cursor;
    if (!data.assets.length) return;
    arrived.set(data.assets);
    for (const { asset_id } of data.assets) onMap.add(asset_id);
    placed.set(onMap.size);
    void readWaiting();
  });
  async function readWaiting() {
    const { data } = await api.GET("/api/v1/lumen/map/waiting", { params: { query: { limit: MAX_WAITING } } });
    if (!data) return;
    waiting.set(data);
    unread.set(data.total);
  }
  poll(15_000, readWaiting);

  return {
    status,
    points,
    regions,
    /** The assets the last look brought: a new list each time. */
    arrived,
    waiting,
    counts: () => (unread() === null ? null : { read: placed(), unread: unread()! }),
    correct: (async (id, change) => {
      const { data, error } = await api.PATCH("/api/v1/lumen/map/regions/{id}", { params: { path: { id } }, body: change });
      if (!data) throw error ?? new Error("region correction failed");
      regions.set(regions().map((region) => (region.id === id ? { ...region, custom_name: data.custom_name, hidden: data.hidden } : region)));
      known.set(regions());
    }) satisfies Correct as Correct,
    /** Reads the map again after it failed. */
    retry: () => {
      status.set("loading");
      void readMap();
    },
  };
}
