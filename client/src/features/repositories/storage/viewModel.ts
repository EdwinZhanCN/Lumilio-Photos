import type { components } from "lumilio-api";
type StorageViewResponse = components["schemas"]["StorageViewResponseDTO"];
import { normalizeRepositoryRole } from "../options";
import { deriveStorageLabel, type StorageLabel } from "./labels";
import type { LocationFacts } from "./storageStatus";

type StorageRepositoryViewDTO = components["schemas"]["StorageRepositoryViewDTO"];
type StorageLocationViewDTO = components["schemas"]["StorageLocationViewDTO"];
type StorageCapacityGroupDTO = components["schemas"]["StorageCapacityGroupDTO"];

/**
 * One Repository's availability. Reading and writing are separate facts, but
 * the page shows one dominant state per row; the Inspector keeps the write
 * policy detail.
 */
export type RepositoryState = "available" | "scanning" | "importing" | "low_space" | "paused" | "read_only" | "offline" | "identity_error" | "recovery_required" | "maintenance";

export type VerificationState = "never" | "verified" | "partial" | "failed";

/** The closed row-command vocabulary the Server's role-aware policy emits. */
export type RepositoryAction = "verify" | "rename" | "detach" | "reconnect";

export type RepositoryActionBlock = {
  action: RepositoryAction;
  blockers: string[];
  alternatives: string[];
};

const REPOSITORY_ACTIONS: readonly RepositoryAction[] = ["verify", "rename", "detach", "reconnect"];

function isRepositoryAction(value: unknown): value is RepositoryAction {
  return typeof value === "string" && (REPOSITORY_ACTIONS as readonly string[]).includes(value);
}

export type RepositoryCapacity = {
  capacityGroupId: string;
  totalBytes: number | null;
  availableBytes: number | null;
  capacityKnown: boolean;
  groupingKnown: boolean;
};

/**
 * A Repository row. Capacity travels with the row because it is measured at
 * that Repository's path: one Storage Location can hold Repositories on
 * different mounts, so a Location-level figure would be wrong for at least one
 * of them. The storage label names where the figure was measured.
 */
export type RepositoryRow = {
  id: string;
  name: string;
  role: "primary" | "regular";
  state: RepositoryState;
  assetCount: number;
  missingCount?: number;
  trashCount?: number;
  trashBytes?: number;
  /** Inherited trashed files held out of automatic expiry until the user decides. */
  trashHeldCount?: number;
  /** Preserved private files awaiting a decision in the recovery inventory. */
  recoveryItemCount?: number;
  verification: VerificationState;
  /** When the last scan finished, or started while it runs; null when never. */
  lastScanAt: string | null;
  storageLocationId: string | null;
  storage: StorageLabel;
  filesystem: string;
  capacity: RepositoryCapacity | null;
  /**
   * Row commands the Server admits on current facts. The menu renders from
   * this list and never invents a protected action; a missing list means the
   * Server offered nothing beyond reading.
   */
  actions: RepositoryAction[];
  unavailableActions: RepositoryActionBlock[];
};

/** The closed Location-command vocabulary the Server's kind-aware policy emits. */
export type StorageLocationAction = "reconnect" | "detach";

export type StorageLocationActionBlock = {
  action: StorageLocationAction;
  blockers: string[];
  alternatives: string[];
};

const STORAGE_LOCATION_ACTIONS: readonly StorageLocationAction[] = ["reconnect", "detach"];

function isStorageLocationAction(value: unknown): value is StorageLocationAction {
  return typeof value === "string" && (STORAGE_LOCATION_ACTIONS as readonly string[]).includes(value);
}

export type StorageLocationGroup = {
  id: string;
  name: string;
  kind: "default" | "external" | "unknown";
  canRemove: boolean;
  blockingReason?: string;
  /**
   * Location commands the Server admits on current facts: Reconnect only
   * while the registered original is positively unavailable, Detach only for
   * an empty external Location. The menu renders from this list.
   */
  actions: StorageLocationAction[];
  unavailableActions: StorageLocationActionBlock[];
  /** Its folder, whether it can be reached, and the capacity measured there. */
  facts: LocationFacts;
  repositories: RepositoryRow[];
};

export type StorageView = {
  locations: StorageLocationGroup[];
  /** Repositories whose Storage Location is not registered in this instance. */
  unlinked: RepositoryRow[];
  observedAt: string | null;
  repositoryCount: number;
  /** Rows a reader must act on: anything that is not plainly available. */
  attentionCount: number;
};

export const EMPTY_STORAGE_VIEW: StorageView = {
  locations: [],
  unlinked: [],
  observedAt: null,
  repositoryCount: 0,
  attentionCount: 0,
};

function mapVerification(verification: StorageRepositoryViewDTO["verification"]): VerificationState {
  switch (verification?.status) {
    case undefined:
    case "":
      return "never";
    case "failed":
      return "failed";
    // An offline or cancelled scan did not cover the whole repository.
    case "offline":
    case "cancelled":
      return "partial";
    default:
      return "verified";
  }
}

function mapRepositoryState(repository: StorageRepositoryViewDTO): RepositoryState {
  const reachability = repository.reachability ?? "active";
  if (reachability === "offline") return "offline";
  if (reachability === "identity_error") return "identity_error";
  if (reachability === "recovery_required") return "recovery_required";
  if (reachability === "maintenance") return "maintenance";
  if (reachability === "read_only") return "read_only";

  const activity = repository.activity ?? repository.write_policy?.activity ?? "idle";
  if (activity === "scanning") return "scanning";
  if (activity === "importing") return "importing";
  if (activity === "paused") return "paused";

  if (repository.write_policy?.pause_reason === "low_space") return "low_space";

  return "available";
}

type CapacityFacts = Omit<RepositoryCapacity, "capacityGroupId">;

function mapCapacityGroups(groups: StorageCapacityGroupDTO[] | undefined): Map<string, CapacityFacts> {
  const byId = new Map<string, CapacityFacts>();
  for (const group of groups ?? []) {
    const id = group.id;
    if (!id) continue;
    byId.set(id, {
      totalBytes: group.total_bytes ?? null,
      availableBytes: group.available_bytes ?? null,
      capacityKnown: group.capacity_known === true,
      groupingKnown: group.grouping_known === true,
    });
  }
  return byId;
}

function mapRepositoryRow(repository: StorageRepositoryViewDTO, capacityGroups: Map<string, CapacityFacts>): RepositoryRow | null {
  const id = repository.id;
  if (!id) return null;

  const role = normalizeRepositoryRole(repository.role);
  if (role !== "primary" && role !== "regular") return null;

  const capacityGroupId = repository.capacity_group_id;
  const group = capacityGroupId ? capacityGroups.get(capacityGroupId) : undefined;

  return {
    id,
    name: repository.name ?? id,
    role,
    state: mapRepositoryState(repository),
    assetCount: repository.asset_count ?? 0,
    missingCount: repository.missing_count ?? 0,
    trashCount: repository.trash_count ?? 0,
    trashBytes: repository.trash_bytes ?? 0,
    trashHeldCount: repository.trash_held_count ?? 0,
    recoveryItemCount: repository.recovery_item_count ?? 0,
    verification: mapVerification(repository.verification),
    lastScanAt: repository.last_scan_at ?? null,
    storageLocationId: repository.storage_location_id ?? null,
    storage: deriveStorageLabel(repository.mount_path),
    filesystem: repository.filesystem ?? "",
    capacity: capacityGroupId && group ? { capacityGroupId, ...group } : null,
    actions: (repository.actions ?? []).filter(isRepositoryAction),
    unavailableActions: (repository.unavailable_actions ?? []).flatMap((block) =>
      isRepositoryAction(block.action)
        ? [
            {
              action: block.action,
              blockers: block.blockers ?? [],
              alternatives: block.alternatives ?? [],
            },
          ]
        : [],
    ),
  };
}

/** Every figure is null when it was not measured, so the page draws a dash rather than a guess. */
function mapLocationFacts(location: StorageLocationViewDTO, groups: Map<string, CapacityFacts>): LocationFacts {
  const group = groups.get(location.capacity_group_id ?? "");
  const total = group?.capacityKnown ? group.totalBytes : null;
  const free = group?.capacityKnown ? group.availableBytes : null;
  const measured = total !== null && free !== null && total >= free;
  return {
    path: location.path || null,
    usedBytes: measured ? total - free : null,
    freeBytes: measured ? free : null,
    totalBytes: measured ? total : null,
    capacityGroupId: location.capacity_group_id || null,
    sharingKnown: group?.groupingKnown === true,
    offline: location.reachability === "offline" || location.reachability === "error",
  };
}

/**
 * Builds the page model: Storage Location groups, each holding the Repositories
 * that belong to it. Every Repository appears exactly once. Nothing is grouped
 * by backing storage — that identity travels per row as a label, so the page
 * structure never changes shape with the data.
 */
export function buildStorageView(data?: StorageViewResponse): StorageView {
  if (!data) return EMPTY_STORAGE_VIEW;

  const capacityGroups = mapCapacityGroups(data.capacity_groups);
  const rows = (data.repositories ?? []).map((repository) => mapRepositoryRow(repository, capacityGroups)).filter((row): row is RepositoryRow => row != null);

  const locationsById = new Map<string, StorageLocationViewDTO>();
  for (const location of data.storage_locations ?? []) {
    if (location.id) locationsById.set(location.id, location);
  }

  const rowsByLocation = new Map<string, RepositoryRow[]>();
  const unlinked: RepositoryRow[] = [];
  for (const row of rows) {
    const locationId = row.storageLocationId;
    if (locationId && locationsById.has(locationId)) {
      const list = rowsByLocation.get(locationId) ?? [];
      list.push(row);
      rowsByLocation.set(locationId, list);
    } else {
      unlinked.push(row);
    }
  }

  const locations: StorageLocationGroup[] = [];
  for (const [id, location] of locationsById) {
    locations.push({
      id,
      name: location.name ?? id,
      kind: location.kind === "default" || location.kind === "external" ? location.kind : "unknown",
      canRemove: location.can_remove === true,
      blockingReason: location.blocking_reason,
      actions: (location.actions ?? []).filter(isStorageLocationAction),
      unavailableActions: (location.unavailable_actions ?? []).flatMap((block) =>
        isStorageLocationAction(block.action)
          ? [
              {
                action: block.action,
                blockers: block.blockers ?? [],
                alternatives: block.alternatives ?? [],
              },
            ]
          : [],
      ),
      facts: mapLocationFacts(location, capacityGroups),
      repositories: rowsByLocation.get(id) ?? [],
    });
  }

  return {
    locations,
    unlinked,
    observedAt: data.observed_at ?? null,
    repositoryCount: rows.length,
    attentionCount: rows.filter((row) => row.state !== "available").length,
  };
}
