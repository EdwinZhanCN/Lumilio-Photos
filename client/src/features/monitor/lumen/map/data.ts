// The map's own reads: the whole of it once per revision, then only what
// joined it, and the assets Lumi has still to read.
import { batch, effect, signal, untracked } from "nsh";
import type { components } from "lumilio-api";
import { refreshMediaToken } from "../../../../lib/assets";
import { api } from "../../../../lib/session";
import { poll } from "../../poll";
import type { RegionDTO } from "./regions";
import { MAX_WAITING, Points } from "./scene";

type Schemas = components["schemas"];
export type Arrival = Schemas["LumenArrivalDTO"];
export type Waiting = Schemas["LumenWaitingDTO"];
export type AssetDetail = Schemas["LumenAssetDetailDTO"];

/** `none`: Lumi has not read enough for a map. */
export type MapStatus = "loading" | "error" | "none" | "ready";

/** Reads the map for as long as the calling component lives. */
export function readMeaningMap() {
  const status = signal<MapStatus>("loading");
  /** Null only until the first read: without a map there are still the assets that wait. */
  const points = signal<Points | null>(null);
  const regions = signal<RegionDTO[]>([]);
  const arrived = signal<Arrival[]>([]);
  const waiting = signal<Waiting>({ total: 0, assets: [] });
  /** How many of the person's own assets Lumi has read, and how many it has not. */
  const counts = signal({ read: 0, unread: 0 });
  let revision = 0;
  let cursor = 0;

  async function readMap() {
    const { data } = await api.GET("/api/v1/lumen/map", {}).catch(() => ({ data: undefined }));
    if (!data) {
      if (!untracked(points)) status.set("error");
      return;
    }
    if (untracked(points) && data.revision === revision) return;
    ({ revision, cursor } = data);
    // The assets' regions are indices into the regions: neither is right without the other.
    batch(() => {
      regions.set(data.regions);
      points.set(new Points(data.assets));
      counts.set({ ...counts(), read: data.assets.ids.length });
      status.set(revision ? "ready" : "none");
    });
  }
  poll(5_000, async () => {
    // The pictures' addresses carry it, and a page may be open for longer than it lasts.
    await refreshMediaToken();
    if (!revision) return readMap();
    const { data } = await api.GET("/api/v1/lumen/map/arrivals", { params: { query: { revision, after: cursor } } });
    if (!data) return;
    if (data.revision !== revision) return readMap();
    cursor = data.cursor;
    if (!data.assets.length) return;
    arrived.set(data.assets);
    const { read, unread } = counts();
    counts.set({ read: read + data.assets.length, unread: Math.max(0, unread - data.assets.length) });
  });
  poll(15_000, async () => {
    const { data } = await api.GET("/api/v1/lumen/map/waiting", { params: { query: { limit: MAX_WAITING } } });
    if (!data) return;
    waiting.set(data);
    counts.set({ ...counts(), unread: data.total });
  });

  return {
    status,
    points,
    regions,
    /** The assets the last look brought: a new list each time. */
    arrived,
    waiting,
    counts,
    /** Names a region, or hides its name. */
    async correct(id: string, change: Schemas["UpdateLumenRegionRequestDTO"]): Promise<void> {
      const { data, error } = await api.PATCH("/api/v1/lumen/map/regions/{id}", { params: { path: { id } }, body: change });
      if (!data) throw error ?? new Error("region correction failed");
      regions.set(regions().map((region) => (region.id === id ? { ...region, custom_name: data.custom_name, hidden: data.hidden } : region)));
    },
  };
}

/** What was read of an asset: null when Lumi knows nothing of it. */
export type Finding = AssetDetail | null | "failed";

/** What Lumi found in the asset `id` names, a moment after it does; undefined until it is read. */
export function readAsset(id: () => string | null, after = 0): () => Finding | undefined {
  const read = signal<{ id: string; found: Finding } | null>(null);
  effect(() => {
    const wanted = id();
    if (!wanted) return;
    const timer = setTimeout(async () => {
      const found = await api.GET("/api/v1/lumen/map/assets/{id}", { params: { path: { id: wanted } } }).then(
        ({ data, response }) => data ?? (response.status === 404 ? null : ("failed" as const)),
        () => "failed" as const,
      );
      if (untracked(id) === wanted) read.set({ id: wanted, found });
    }, after);
    return () => clearTimeout(timer);
  });
  return () => (read()?.id === id() ? read()?.found : undefined);
}
