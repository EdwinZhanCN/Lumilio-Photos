import type { components } from "@/lib/http-commons/schema.d.ts";

type Schemas = components["schemas"];

/*
 * Complete storage records as the Server serializes them. A test overrides
 * only the facts it exercises, so the fixtures keep up with the contract's
 * required fields in one place.
 */

/** An empty, detachable external Storage Location. */
export function storageLocationFixture(
  overrides: Partial<Schemas["StorageLocationViewDTO"]> = {},
): Schemas["StorageLocationViewDTO"] {
  return {
    id: "00000000-0000-4000-8000-0000000000a1",
    name: "Storage Location",
    kind: "external",
    can_remove: true,
    files_preserved: true,
    repository_count: 0,
    actions: [],
    unavailable_actions: [],
    ...overrides,
  };
}

/** An available, idle regular Repository with nothing to recover. */
export function storageRepositoryFixture(
  overrides: Partial<Schemas["StorageRepositoryViewDTO"]> = {},
): Schemas["StorageRepositoryViewDTO"] {
  return {
    id: "00000000-0000-4000-8000-0000000000b1",
    name: "Repository",
    role: "regular",
    reachability: "active",
    activity: "idle",
    write_policy: { activity: overrides.activity ?? "idle" },
    missing_count: 0,
    trash_count: 0,
    trash_bytes: 0,
    trash_held_count: 0,
    recovery_item_count: 0,
    actions: [],
    unavailable_actions: [],
    ...overrides,
  };
}

/** What the Server measured at a writable local folder. */
export function storageDiagnosticFixture(
  overrides: Partial<Schemas["StorageDiagnosticDTO"]> = {},
): Schemas["StorageDiagnosticDTO"] {
  const path = overrides.path ?? "/data/storage";
  return {
    target_type: "storage_location",
    target_id: "00000000-0000-4000-8000-0000000000a1",
    name: "",
    path,
    canonical_path: path,
    reachability: "active",
    writable: true,
    capacity_known: false,
    case_behavior_known: true,
    case_sensitive: true,
    mount_fingerprint_changed: false,
    network_filesystem: false,
    removable_likely: false,
    ...overrides,
  };
}

/** A succeeded command a signed-in administrator confirmed in the Web. */
export function lifecycleAuditEventFixture(
  overrides: Partial<Schemas["LifecycleAuditEventDTO"]> = {},
): Schemas["LifecycleAuditEventDTO"] {
  return {
    event_id: "00000000-0000-4000-8000-0000000000e1",
    occurred_at: "2026-09-19T00:00:00Z",
    actor: "web:user:1",
    action: "create_repository",
    target_type: "repository",
    source: "web",
    confirmation_type: "none",
    result: "succeeded",
    ...overrides,
  };
}

/** A Repository that admits reads and uploads. */
export function storageTargetFixture(
  overrides: Partial<Schemas["StorageTargetDTO"]> = {},
): Schemas["StorageTargetDTO"] {
  return {
    id: "00000000-0000-4000-8000-0000000000b1",
    name: "Repository",
    role: "regular",
    read: { allowed: true, reasons: [] },
    upload: { allowed: true, reasons: [] },
    ...overrides,
  };
}
