// Copied from web/src/features/repositories/flows/storage-panel/storageStatus.ts
// (contract 1). The one change: a diagnostics item is the Server's raw DTO, so
// its kind is `target_type` where web/'s normalized item says `entityType`.
import type { RepositoryRow, RepositoryState, StorageLocationGroup, StorageView } from "./viewModel";

/** The fields of a `/storage/diagnostics` item this reads. */
export type StorageDiagnostic = {
  target_type?: string;
  target_id?: string;
  path?: string;
  capacity_known?: boolean;
  total_bytes?: number;
  available_bytes?: number;
  device?: string;
  mount_id?: string;
  mount_fingerprint?: string;
  reachability?: string;
};

/**
 * What the Server measured at one Storage Location's folder, from the
 * diagnostics read model. Every figure is `null` when it was not measured, so
 * the page draws a dash rather than a guess.
 */
export type LocationFacts = {
  path: string | null;
  usedBytes: number | null;
  freeBytes: number | null;
  totalBytes: number | null;
  /** The device the figures were sampled on, to count shared storage once. */
  deviceKey: string | null;
  /** The Server reports the registered folder as offline or in error. */
  offline: boolean;
};

export const UNMEASURED_LOCATION: LocationFacts = {
  path: null,
  usedBytes: null,
  freeBytes: null,
  totalBytes: null,
  deviceKey: null,
  offline: false,
};

/** Reads one Storage Location's facts out of the diagnostics items. */
export function locationFactsFrom(
  items: readonly StorageDiagnostic[] | undefined,
  locationId: string,
): LocationFacts {
  const item = items?.find(
    (candidate) =>
      candidate.target_type === "storage_location" && candidate.target_id === locationId,
  );
  if (!item) return UNMEASURED_LOCATION;
  const measured =
    item.capacity_known === true &&
    typeof item.total_bytes === "number" &&
    typeof item.available_bytes === "number" &&
    item.total_bytes >= item.available_bytes;
  const total = measured ? (item.total_bytes ?? null) : null;
  const free = measured ? (item.available_bytes ?? null) : null;
  return {
    path: item.path ? item.path : null,
    usedBytes: total !== null && free !== null ? total - free : null,
    freeBytes: free,
    totalBytes: total,
    deviceKey: item.device || item.mount_id || item.mount_fingerprint || null,
    offline: item.reachability === "offline" || item.reachability === "error",
  };
}

/** A Storage Location the Server positively reports as unreachable. */
export function isLocationUnreachable(group: StorageLocationGroup, facts: LocationFacts): boolean {
  return group.actions.includes("reconnect") || facts.offline;
}

/** Repository states that put the Repository in the attention group. */
const ATTENTION_STATES: ReadonlySet<RepositoryState> = new Set([
  "offline",
  "identity_error",
  "recovery_required",
  "low_space",
  "read_only",
]);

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
 * Free space is stated only when every reachable Location was measured and its
 * device is known, so shared storage is never counted twice and an unmeasured
 * Location never makes the figure look complete.
 */
export function summarizeStorage(
  view: StorageView,
  factsFor: (locationId: string) => LocationFacts,
): StorageSummary {
  const rows = [...view.locations.flatMap((group) => group.repositories), ...view.unlinked];
  const unreachableLocations = view.locations.filter((group) =>
    isLocationUnreachable(group, factsFor(group.id)),
  );
  const offlineRepositories = rows.filter((row) => row.state === "offline");
  const attentionRepositories = rows.filter(
    (row) => row.state !== "offline" && repositoryNeedsAttention(row),
  );
  const missingRepositories = rows.filter((row) => (row.missingCount ?? 0) > 0);
  const missingAssets = missingRepositories.reduce((sum, row) => sum + (row.missingCount ?? 0), 0);

  const reachable = view.locations.filter((group) => !unreachableLocations.includes(group));
  const devices = new Map<string, number>();
  let complete = reachable.length > 0;
  for (const group of reachable) {
    const facts = factsFor(group.id);
    if (facts.freeBytes === null || facts.deviceKey === null) {
      complete = false;
      break;
    }
    devices.set(facts.deviceKey, facts.freeBytes);
  }
  const freeBytes = complete ? [...devices.values()].reduce((sum, bytes) => sum + bytes, 0) : null;

  return {
    unreachableLocations,
    offlineRepositories,
    attentionRepositories,
    missingRepositories,
    missingAssets,
    freeBytes,
  };
}
