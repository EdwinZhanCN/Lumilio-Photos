import { expect, test } from "nsh/test";
import { locationFactsFrom, summarizeStorage, UNMEASURED_LOCATION } from "./storageStatus";
import type { RepositoryRow, StorageLocationGroup, StorageView } from "./viewModel";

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
const group = (id: string, repositories: RepositoryRow[], actions: StorageLocationGroup["actions"] = []): StorageLocationGroup =>
  ({ id, name: id, kind: "external", repositories, actions }) as unknown as StorageLocationGroup;

test("a Location's facts are measured only when capacity is known and consistent", () => {
  expect(locationFactsFrom([], "l1")).toEqual(UNMEASURED_LOCATION);
  const facts = locationFactsFrom([{ target_type: "storage_location", target_id: "l1", capacity_known: true, total_bytes: 100, available_bytes: 40, device: "d1", path: "/x" }], "l1");
  expect(facts).toEqual({ path: "/x", usedBytes: 60, freeBytes: 40, totalBytes: 100, deviceKey: "d1", offline: false });
  expect(locationFactsFrom([{ target_type: "storage_location", target_id: "l1", capacity_known: true, total_bytes: 10, available_bytes: 40 }], "l1").freeBytes).toBeNull();
  expect(locationFactsFrom([{ target_type: "storage_location", target_id: "l1", reachability: "offline" }], "l1").offline).toBe(true);
});

test("the summary sorts rows into offline, attention and missing, and counts shared storage once", () => {
  const view: StorageView = {
    locations: [group("l1", [row("a", { state: "offline" }), row("b", { state: "low_space" }), row("c", { missingCount: 3 })]), group("l2", [row("d")]), group("l3", [], ["reconnect"])],
    unlinked: [],
    observedAt: null,
    repositoryCount: 4,
    attentionCount: 0,
  };
  const facts = (id: string) => (id === "l3" ? UNMEASURED_LOCATION : { ...UNMEASURED_LOCATION, freeBytes: 50, deviceKey: "same" });
  const summary = summarizeStorage(view, facts);
  expect(summary.unreachableLocations.map((g) => g.id)).toEqual(["l3"]);
  expect(summary.offlineRepositories.map((r) => r.id)).toEqual(["a"]);
  expect(summary.attentionRepositories.map((r) => r.id)).toEqual(["b"]);
  expect(summary.missingAssets).toBe(3);
  // l1 and l2 share a device: 50 free, not 100.
  expect(summary.freeBytes).toBe(50);
  // An unmeasured reachable Location makes the figure unknown.
  expect(summarizeStorage(view, (id) => (id === "l2" ? UNMEASURED_LOCATION : facts(id))).freeBytes).toBeNull();
});
