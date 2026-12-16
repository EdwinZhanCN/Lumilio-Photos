// Database backups (web/'s useBackups and useSystemSettings' backup part):
// the list, create, delete, download, and restore as a durable operation the
// page follows across the Server's restart.
import type { components } from "lumilio-api";
import { api, session } from "../../../lib/session";
import { readPreference, writePreference } from "../../../platform/storage";
import { downloadAuthenticated } from "../../../platform/download";

type Schemas = components["schemas"];
export type BackupEntry = Schemas["BackupEntryDTO"];
export type BackupSettings = { enabled?: boolean; interval_hours?: number; keep_last?: number };
export interface RestoreOperation {
  id: string;
  backup_name: string;
  status: string;
  requested_at: string;
  updated_at: string;
  problem?: Schemas["ProblemReference"];
}

export const TERMINAL_RESTORE = new Set(["completed", "rolled_back", "failed"]);

export async function listBackups(): Promise<BackupEntry[]> {
  const { data, error } = await api.GET("/api/v1/settings/backups");
  if (!data) throw error ?? new Error("backups failed");
  return (data as { backups?: BackupEntry[] }).backups ?? [];
}

export async function createBackup(): Promise<void> {
  const { response, error } = await api.POST("/api/v1/settings/backups", {} as never);
  if (!response.ok) throw error ?? new Error("backup failed");
}

export async function deleteBackup(name: string): Promise<void> {
  const { response, error } = await api.DELETE("/api/v1/settings/backups/{name}", { params: { path: { name } } });
  if (!response.ok) throw error ?? new Error("delete failed");
}

export function downloadBackup(name: string): Promise<string> {
  return downloadAuthenticated(`${session.origin}/api/v1/settings/backups/${encodeURIComponent(name)}/download`, session.authHeaders(), name);
}

const isOperation = (value: unknown): value is RestoreOperation => {
  const candidate = value as Partial<RestoreOperation> | null;
  return typeof candidate?.id === "string" && typeof candidate.status === "string" && typeof candidate.backup_name === "string";
};

/** Accepts the restore; resolves with the durable receipt before the Server restarts. */
export async function restoreBackup(name: string): Promise<RestoreOperation> {
  const response = await session.request(`/api/v1/settings/backups/${encodeURIComponent(name)}/restore`, { method: "POST", headers: { Accept: "application/json" } });
  const body = await response.json().catch(() => null);
  if (!response.ok || !isOperation(body)) throw body ?? new Error("restore failed");
  return body;
}

/** The receipt, or null while the Server is between generations (a transport failure). */
export async function readRestore(id: string): Promise<RestoreOperation | null> {
  try {
    const response = await session.request(`/api/v1/settings/backup-restores/${encodeURIComponent(id)}`, { headers: { Accept: "application/json" } });
    const body = await response.json().catch(() => null);
    return response.ok && isOperation(body) ? body : null;
  } catch {
    return null;
  }
}

export async function latestRestore(): Promise<RestoreOperation | null> {
  const response = await session.request("/api/v1/settings/backup-restores/latest", { headers: { Accept: "application/json" } }).catch(() => null);
  if (!response?.ok) return null;
  const body = await response.json().catch(() => null);
  return isOperation(body) ? body : null;
}

// web/'s restoreOperation state: the receipt survives a reload of the page.
export const readRestoreId = () => readPreference<string | null>("restoreOperationId", null);
export const saveRestoreId = (id: string | null) => writePreference("restoreOperationId", id);

export async function loadBackupSettings(): Promise<BackupSettings | null> {
  const { data } = await api.GET("/api/v1/settings/system");
  return ((data as { backup?: BackupSettings } | undefined)?.backup ?? null);
}

export async function patchBackupSettings(patch: BackupSettings): Promise<BackupSettings | null> {
  const { data, error } = await api.PATCH("/api/v1/settings/system", { body: { backup: patch } as never });
  if (!data) throw error ?? new Error("settings failed");
  return (data as { backup?: BackupSettings }).backup ?? null;
}
