// What the Storage page's status sentence and Attention group are made of
// (web/'s storageStatus), read from the served storage view alone.
import type { RepositoryRow, RepositoryState, StorageLocationGroup, StorageView } from "./viewModel";

/** What the Server measured at one Storage Location's folder; a figure is `null` when it was not measured. */
export type LocationFacts = {
  path: string | null;
  usedBytes: number | null;
  freeBytes: number | null;
  totalBytes: number | null;
  /** The capacity pool the folder is in, to count shared storage once. */
  capacityGroupId: string | null;
  /** Whether the Server proved which folders share that pool. */
  sharingKnown: boolean;
  /** The Server reports the registered folder as offline or in error. */
  offline: boolean;
};

/** A Storage Location the Server positively reports as unreachable. */
export function isLocationUnreachable(group: StorageLocationGroup): boolean {
  return group.actions.includes("reconnect") || group.facts.offline;
}

/** Repository states that put the Repository in the attention group. */
const ATTENTION_STATES: ReadonlySet<RepositoryState> = new Set(["offline", "identity_error", "recovery_required", "low_space", "read_only"]);

export function repositoryNeedsAttention(row: RepositoryRow): boolean {
  return ATTENTION_STATES.has(row.state);
}

export type StorageSummary = {
  unreachableLocations: StorageLocationGroup[];
  offlineRepositories: RepositoryRow[];
  attentionRepositories: RepositoryRow[];
  missingRepositories: RepositoryRow[];
  missingAssets: number;
  /** Free bytes across distinct storage, or `null` when any of it is unmeasured. */
  freeBytes: number | null;
};

/**
 * The facts the status sentence is made of, derived from the served view only.
 * Free space is stated only when every reachable Location was measured and,
 * with more than one, the Server knows which share their storage: shared
 * storage is never counted twice and an unmeasured Location never makes the
 * figure look complete.
 */
export function summarizeStorage(view: StorageView): StorageSummary {
  const rows = [...view.locations.flatMap((group) => group.repositories), ...view.unlinked];
  const unreachableLocations = view.locations.filter((group) => isLocationUnreachable(group));
  const offlineRepositories = rows.filter((row) => row.state === "offline");
  const attentionRepositories = rows.filter((row) => row.state !== "offline" && repositoryNeedsAttention(row));
  const missingRepositories = rows.filter((row) => (row.missingCount ?? 0) > 0);
  const missingAssets = missingRepositories.reduce((sum, row) => sum + (row.missingCount ?? 0), 0);

  const reachable = view.locations.filter((group) => !unreachableLocations.includes(group));
  const measured = reachable.length > 0 && reachable.every(({ facts }) => facts.freeBytes !== null && (facts.sharingKnown || reachable.length === 1));
  const pools = new Map(reachable.map(({ facts }) => [facts.capacityGroupId, facts.freeBytes ?? 0]));
  const freeBytes = measured ? [...pools.values()].reduce((sum, bytes) => sum + bytes, 0) : null;

  return {
    unreachableLocations,
    offlineRepositories,
    attentionRepositories,
    missingRepositories,
    missingAssets,
    freeBytes,
  };
}
