import { expect, test } from "nsh/test";
import type { components } from "lumilio-api";
import { summarizeStorage, type LocationFacts } from "./storageStatus";
import { buildStorageView, type RepositoryRow, type StorageLocationGroup, type StorageView } from "./viewModel";

const row = (id: string, extra: Partial<RepositoryRow> = {}): RepositoryRow =>
  ({
    id,
    name: id,
    role: "regular",
    state: "available",
    assetCount: 1,
    verification: "verified",
    storageLocationId: "l1",
    storage: { kind: "unknown" },
    filesystem: "",
    capacity: null,
    actions: [],
    unavailableActions: [],
    ...extra,
  }) as RepositoryRow;
const unmeasured: LocationFacts = { path: null, usedBytes: null, freeBytes: null, totalBytes: null, capacityGroupId: null, sharingKnown: false, offline: false };
const pool = (capacityGroupId: string, freeBytes: number, sharingKnown = true): LocationFacts => ({ ...unmeasured, capacityGroupId, freeBytes, sharingKnown });
const group = (id: string, facts: LocationFacts, repositories: RepositoryRow[] = [], actions: StorageLocationGroup["actions"] = []): StorageLocationGroup =>
  ({ id, name: id, kind: "external", facts, repositories, actions }) as unknown as StorageLocationGroup;
const viewOf = (locations: StorageLocationGroup[]): StorageView => ({ locations, unlinked: [], observedAt: null, repositoryCount: 0, attentionCount: 0 });

test("a Location's facts come from the storage view, measured only when capacity is known and consistent", () => {
  const location = (id: string, capacity_group_id: string, reachability = "active") => ({ id, name: id, kind: "external", path: `/mnt/${id}`, reachability, capacity_group_id });
  const view = buildStorageView({
    observed_at: "2025-03-10T10:00:00Z",
    repositories: [],
    capacity_groups: [
      { id: "0", grouping_known: true, capacity_known: true, total_bytes: 100, available_bytes: 40 },
      { id: "1", grouping_known: true, capacity_known: true, total_bytes: 10, available_bytes: 40 },
      { id: "2", grouping_known: false, capacity_known: false },
    ],
    storage_locations: [location("a", "0"), location("b", "1"), location("c", "2", "offline")],
  } as unknown as components["schemas"]["StorageViewResponseDTO"]);
  const facts = view.locations.map((entry) => entry.facts);
  expect(facts[0]).toEqual({ path: "/mnt/a", usedBytes: 60, freeBytes: 40, totalBytes: 100, capacityGroupId: "0", sharingKnown: true, offline: false });
  expect(facts[1]!.freeBytes).toBeNull();
  expect(facts[2]).toEqual({ ...unmeasured, path: "/mnt/c", capacityGroupId: "2", offline: true });
});

test("the summary sorts rows into offline, attention and missing", () => {
  const rows = [row("a", { state: "offline" }), row("b", { state: "low_space" }), row("c", { missingCount: 3 })];
  const summary = summarizeStorage(viewOf([group("l1", pool("0", 50), rows), group("l2", { ...unmeasured, offline: true }), group("l3", unmeasured, [], ["reconnect"])]));
  expect(summary.unreachableLocations.map((g) => g.id)).toEqual(["l2", "l3"]);
  expect(summary.offlineRepositories.map((r) => r.id)).toEqual(["a"]);
  expect(summary.attentionRepositories.map((r) => r.id)).toEqual(["b"]);
  expect(summary.missingAssets).toBe(3);
});

test("free space counts shared storage once and is unknown while any of it is", () => {
  const free = (...facts: LocationFacts[]) => summarizeStorage(viewOf(facts.map((fact, index) => group(`l${index}`, fact)))).freeBytes;
  expect(free(pool("0", 50), pool("0", 50), pool("1", 20))).toBe(70);
  expect(free(pool("0", 50), unmeasured)).toBeNull();
  // Two folders that may share a disk are not added up; one alone is exact.
  expect(free(pool("0", 50, false), pool("1", 50, false))).toBeNull();
  expect(free(pool("0", 50, false))).toBe(50);
  expect(free()).toBeNull();
});
