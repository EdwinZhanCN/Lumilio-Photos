// The Storage page's Server calls (web/'s useStorageView, useRepositoryLatestScan,
// useStorageAssessment, useCreateRepository and the scan command).
import type { components } from "lumilio-api";
import { api, session } from "../../../lib/session";
import { downloadAuthenticated } from "../../../platform/download";
import { buildStorageView, type StorageView } from "./viewModel";

type Schemas = components["schemas"];

export async function loadStorageView(): Promise<StorageView> {
  const { data, error } = await api.GET("/api/v1/storage/view");
  if (!data) throw error ?? new Error("storage view failed");
  return buildStorageView(data as Schemas["StorageViewResponseDTO"]);
}

/** When the last scan finished, or started while it runs; null when never (404). */
export async function latestScanAt(repositoryId: string): Promise<string | null> {
  const { data } = await api.GET("/api/v1/storage/repositories/{id}/verifications/latest", { params: { path: { id: repositoryId } } });
  const run = data as Schemas["RepositoryScanRunDTO"] | undefined;
  return run?.finished_at ?? run?.started_at ?? run?.created_at ?? null;
}

export async function scanRepository(repositoryId: string): Promise<Schemas["RepositoryScanQueuedDTO"]> {
  const { data, error } = await api.POST("/api/v1/storage/repositories/{id}/verifications", { params: { path: { id: repositoryId } } });
  if (!data) throw error ?? new Error("scan failed");
  return data as Schemas["RepositoryScanQueuedDTO"];
}

export type Assessment = Schemas["StorageAssessmentDTO"];
export async function assessCreate(storageLocationId: string, directoryName: string): Promise<Assessment> {
  const { data, error } = await api.POST("/api/v1/storage/assessments", {
    body: { intent: "create_repository", storage_location_id: storageLocationId, directory_name: directoryName },
  });
  if (!data) throw error ?? new Error("assessment failed");
  return data as Assessment;
}

export async function createRepository(input: {
  name: string;
  directoryName: string;
  storageLocationId: string;
  storageStrategy: string;
  assessmentToken?: string;
  acknowledgedRisks?: readonly string[];
}) {
  const { data, error, response } = await api.POST("/api/v1/storage/repositories", {
    body: {
      name: input.name,
      directory_name: input.directoryName,
      storage_location_id: input.storageLocationId,
      storage_strategy: input.storageStrategy,
      assessment_token: input.assessmentToken,
      acknowledged_risks: input.acknowledgedRisks?.length ? [...input.acknowledgedRisks] : undefined,
    } as never,
  });
  if (!response.ok) throw error ?? new Error("create failed");
  return data as Schemas["CreateRepositoryResponseDTO"];
}

export type RemovalImpact = Schemas["RepositoryRemovalImpactDTO"];

/** What removing a Repository from Lumilio touches (its files stay on disk). */
export async function removalImpact(repositoryId: string): Promise<RemovalImpact> {
  const { data, error } = await api.POST("/api/v1/storage/repositories/{id}/detach-impact", { params: { path: { id: repositoryId } } });
  if (!data) throw error ?? new Error("impact failed");
  return data as RemovalImpact;
}

/** web/'s useRemoveRepository: the typed name confirms; files are preserved. */
export async function removeRepository(repositoryId: string, confirmationName: string): Promise<{ files_preserved?: boolean }> {
  const { data, error } = await api.POST("/api/v1/storage/repositories/{id}/detach", {
    params: { path: { id: repositoryId } },
    body: { confirmation_name: confirmationName } as never,
  });
  if (!data) throw error ?? new Error("remove failed");
  return data as { files_preserved?: boolean };
}

export async function renameRepository(repositoryId: string, name: string): Promise<void> {
  const { response, error } = await api.POST("/api/v1/storage/repositories/{id}/rename", { params: { path: { id: repositoryId } }, body: { name } as never });
  if (!response.ok) throw error ?? new Error("rename failed");
}

export type RepositoryCandidate = Schemas["RepositoryCandidateDTO"];
export type CandidateAction = "open" | "update_location" | "add_separate";

export async function loadCandidates(): Promise<RepositoryCandidate[]> {
  const { data, error } = await api.GET("/api/v1/storage/candidates");
  if (!data) throw error ?? new Error("candidates failed");
  return (data as { candidates?: RepositoryCandidate[] }).candidates ?? [];
}

/** The Server's open_repository review of exactly one folder. */
export async function assessOpen(directoryName: string): Promise<Assessment> {
  const { data, error } = await api.POST("/api/v1/storage/assessments", { body: { intent: "open_repository", directory_name: directoryName } });
  if (!data) throw error ?? new Error("assessment failed");
  return data as Assessment;
}

/** Opens or resolves a candidate under the review's consent (web/'s candidate mutations). */
export async function decideCandidate(directoryName: string, action: CandidateAction, consent: { assessmentToken?: string; acknowledgedRisks?: readonly string[] }): Promise<{ id?: string }> {
  const consentBody = {
    directory_name: directoryName,
    assessment_token: consent.assessmentToken,
    acknowledged_risks: consent.acknowledgedRisks?.length ? [...consent.acknowledgedRisks] : undefined,
  };
  const idempotency = { "Idempotency-Key": crypto.randomUUID?.() ?? `${Date.now()}-${Math.random()}` };
  const result =
    action === "open"
      ? await api.POST("/api/v1/storage/candidates/open", { params: { header: idempotency } as never, body: consentBody as never })
      : await api.POST("/api/v1/storage/candidates/resolve", { params: { header: idempotency } as never, body: { ...consentBody, resolution: action } as never });
  if (!result.response.ok) throw result.error ?? new Error("candidate failed");
  return (result.data ?? {}) as { id?: string };
}

export type RepositoryRecovery = Schemas["RepositoryRecoveryDTO"];
export async function loadRecovery(repositoryId: string): Promise<RepositoryRecovery> {
  const { data, error } = await api.GET("/api/v1/storage/repositories/{id}/recovery", { params: { path: { id: repositoryId } } });
  if (!data) throw error ?? new Error("recovery failed");
  return data as RepositoryRecovery;
}

const ACTIVE_VERIFICATION_STATUSES = new Set(["queued", "walking", "sweeping"]);

/** web/'s cancelVerification: the latest scan, when it still runs, is asked to stop. */
export async function cancelScan(repositoryId: string): Promise<void> {
  const { data } = await api.GET("/api/v1/storage/repositories/{id}/verifications/latest", { params: { path: { id: repositoryId } } });
  const run = data as Schemas["RepositoryScanRunDTO"] | undefined;
  if (!run?.operation_id || !ACTIVE_VERIFICATION_STATUSES.has(run.status ?? "")) throw new Error("No active verification operation.");
  const { error, response } = await api.POST(
    "/api/v1/storage/repositories/{id}/verifications/{operation_id}/cancel" as never,
    { params: { path: { id: repositoryId, operation_id: run.operation_id } } } as never,
  );
  if (!(response as Response).ok) throw error ?? new Error("cancel failed");
}

/** web/'s detectStacks: how many stacks the Repository's detection made. */
export async function detectStacks(repositoryId: string): Promise<number> {
  const { data, error } = await api.POST("/api/v1/repositories/{id}/stacks/detect" as never, { params: { path: { id: repositoryId } } } as never);
  if (!data) throw error ?? new Error("detect stacks failed");
  return (data as { stacks_created?: number }).stacks_created ?? 0;
}

/** web/'s detectDuplicates: the duplicate groups found in the Repository. */
export async function detectDuplicates(repositoryId: string): Promise<number> {
  const { data, error } = await api.POST("/api/v1/duplicates/detect" as never, { body: { repository_id: repositoryId } } as never);
  if (!data) throw error ?? new Error("detect duplicates failed");
  return (data as { groups?: number }).groups ?? 0;
}

/** web/'s Rebuild location: the Repository's place names are queued again. */
export async function rebuildLocations(repositoryId: string): Promise<void> {
  const { error, response } = await api.POST("/api/v1/locations/rebuild" as never, { body: { repository_id: repositoryId } } as never);
  if (!(response as Response).ok) throw error ?? new Error("rebuild failed");
}

// The whole-Repository lifecycle commands of the row menu (web/'s
// useAssetLifecycle). Assets imports this feature, so they are asked here
// rather than through assets' public entry, which would make a cycle.
export async function emptyRepositoryTrash(repositoryId: string): Promise<void> {
  const { error, response } = await api.POST("/api/v1/assets/empty-trash", { body: { repository_id: repositoryId, confirm: true } });
  if (!response.ok) throw error ?? new Error("empty trash failed");
}

export async function removeRepositoryMissing(repositoryId: string): Promise<void> {
  const { error, response } = await api.POST("/api/v1/assets/remove-missing" as never, { body: { repository_id: repositoryId, confirm: true } } as never);
  if (!(response as Response).ok) throw error ?? new Error("remove missing failed");
}

export type ScanRun = Schemas["RepositoryScanRunDTO"];

/** web/'s useRepositoryVerificationList: the Repository's scans, newest first. */
export async function listScans(repositoryId: string): Promise<ScanRun[]> {
  const { data, error } = await api.GET("/api/v1/storage/repositories/{id}/verifications" as never, { params: { path: { id: repositoryId } } } as never);
  if (!data) throw error ?? new Error("scan history failed");
  return ((data as { scans?: ScanRun[] }).scans ?? []) as ScanRun[];
}

/** One scan's facts (web/'s useRepositoryVerificationDetail). */
export async function getScan(repositoryId: string, operationId: string): Promise<ScanRun> {
  const { data, error } = await api.GET("/api/v1/storage/repositories/{id}/verifications/{operation_id}" as never, { params: { path: { id: repositoryId, operation_id: operationId } } } as never);
  if (!data) throw error ?? new Error("scan failed");
  return data as ScanRun;
}

/** web/'s maintenance commands on the Storage page (useEventRebuild, useRebuildPeopleClusters). */
export async function rebuildEvents(): Promise<void> {
  const { error, response } = await api.POST("/api/v1/events/rebuild" as never, { body: {} } as never);
  if (!(response as Response).ok) throw error ?? new Error("rebuild events failed");
}

export async function rebuildPeople(): Promise<void> {
  const { error, response } = await api.POST("/api/v1/people/rebuild" as never, { params: { query: {} } } as never);
  if (!(response as Response).ok) throw error ?? new Error("rebuild people failed");
}

/** web/'s useRemoveStorageLocation: the registration only; the folder, marker and files stay. */
export async function removeStorageLocation(id: string): Promise<void> {
  const { error, response } = await api.POST("/api/v1/storage/locations/{id}/detach" as never, { params: { path: { id } } } as never);
  if (!(response as Response).ok) throw error ?? new Error("remove location failed");
}

export type RecoveryItem = NonNullable<RepositoryRecovery["items"]>[number];

/** web/'s recoveryItemFilename: the last segment of the item's path. */
export function recoveryItemFilename(item: Pick<RecoveryItem, "path">): string {
  const segments = (item.path ?? "").split("/").filter(Boolean);
  return segments[segments.length - 1] ?? "recovery-item";
}

/** web/'s exportRecoveryItem: the preserved bytes saved as a file; the item stays. */
export function exportRecoveryItem(repositoryId: string, item: Pick<RecoveryItem, "id" | "path">): Promise<string> {
  const path = `/api/v1/storage/repositories/${encodeURIComponent(repositoryId)}/recovery/items/${encodeURIComponent(item.id ?? "")}/content`;
  return downloadAuthenticated(`${session.origin}${path}`, session.authHeaders(), recoveryItemFilename(item));
}

/** web/'s useDeleteRecoveryItem: the item is deleted from disk. */
export async function deleteRecoveryItem(repositoryId: string, itemId: string): Promise<void> {
  const { error, response } = await api.DELETE("/api/v1/storage/repositories/{id}/recovery/items/{item}" as never, { params: { path: { id: repositoryId, item: itemId } } } as never);
  if (!(response as Response).ok) throw error ?? new Error("delete recovery item failed");
}
