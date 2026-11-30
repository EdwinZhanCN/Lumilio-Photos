import type {
  LumenMapData,
  LumenMapState,
  LumenRegion,
} from "../../../model/lumenMap";
import type { Fixture } from "./generateFixture";

export interface FixtureSource {
  state: Extract<LumenMapState, { status: "ready" }>;
  /** Finish reading the next `count` waiting assets: each is delivered as an arrival. */
  release(count: number): number;
  /** How many waiting assets have been read so far. */
  readonly released: number;
  readonly regions: readonly LumenRegion[];
}

/**
 * Serve a fixture through the same adapter types the real Server will fill.
 * `onRegions` is called when a rename or a hide changes the regions, the way a
 * refetch would.
 */
export function createFixtureSource(
  fixture: Fixture,
  onRegions: (regions: readonly LumenRegion[]) => void = () => {},
): FixtureSource {
  const listeners = new Set<(arrived: readonly (typeof fixture.future)[number][]) => void>();
  let released = 0;
  let regions: readonly LumenRegion[] = fixture.regions;

  const change = (id: string, patch: Partial<LumenRegion>) => {
    regions = regions.map((region) => (region.id === id ? { ...region, ...patch } : region));
    onRegions(regions);
  };

  const data: LumenMapData = {
    assets: fixture.placed,
    waiting: fixture.waiting,
    neighbours: (assetId) => fixture.neighbours.get(assetId) ?? [],
    detail: (assetId) => fixture.details.get(assetId) ?? null,
    arrivals: {
      subscribe(listener) {
        listeners.add(listener);
        return () => listeners.delete(listener);
      },
    },
    regionActions: {
      rename: async (regionId, name) => {
        const original = fixture.regions.find((region) => region.id === regionId)?.name ?? null;
        change(regionId, { name: name ?? original });
      },
      setHidden: async (regionId, hidden) => change(regionId, { hidden }),
    },
  };

  return {
    state: { status: "ready", data, regions },
    release(count) {
      const batch = fixture.future.slice(released, released + count);
      released += batch.length;
      if (batch.length > 0) for (const listener of [...listeners]) listener(batch);
      return batch.length;
    },
    get released() {
      return released;
    },
    get regions() {
      return regions;
    },
  };
}
