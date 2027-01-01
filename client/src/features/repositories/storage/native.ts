// The native tasks of the Storage page: an administrator asks for a folder on
// the computer that runs the Server, and the person there chooses it. No path
// is ever in a request from here or in an answer to it.
import { untracked } from "nsh";
import type { components } from "lumilio-api";
import { connection } from "../../connection";
import { api } from "../../../lib/session";
import { desktop, noteOwnRequest } from "../../../platform/desktop";

type Schemas = components["schemas"];
export type NativeTask = Schemas["HostActionDTO"];
export type NativeKind = Schemas["CreateHostActionRequestDTO"]["kind"];
export type NativeResolution = Schemas["ResolveHostActionRequestDTO"]["resolution"];
/** What to ask for: a kind, and what it finds again. */
export interface NativeRequest {
  kind: NativeKind;
  storageLocationId?: string;
  repositoryId?: string;
}

/** Whether this window is the desktop app of the computer that runs the Server. */
export const atTheServer = () => desktop && untracked(connection)?.local === true;

/** Whether someone can choose a folder for the Server. Never from a desktop app that uses another computer's. */
export async function canChooseFolders(): Promise<boolean> {
  if (desktop && !atTheServer()) return false;
  const { data } = await api.GET("/api/v1/storage/native-capability");
  return data?.available === true;
}

/** A key for one request: sent again under it, a request whose answer was lost is still that one. */
export const requestKey = () => crypto.randomUUID?.() ?? `${Date.now()}-${Math.random()}`;

/** Asks for a folder. At the Server's computer the folder dialog opens at once; from elsewhere the person there is asked first. */
export async function requestFolder(key: string, request: NativeRequest, name = ""): Promise<NativeTask> {
  if (atTheServer()) noteOwnRequest(key);
  const { data, error } = await api.POST("/api/v1/storage/native-tasks", {
    params: { header: { "Idempotency-Key": key } },
    body: { kind: request.kind, name: name || undefined, storage_location_id: request.storageLocationId, repository_id: request.repositoryId },
  });
  if (!data) throw error ?? new Error("native task failed");
  return data;
}

/** An unfinished task of this administrator for the same thing, left by a page that was closed. */
export async function unfinishedTask(request: NativeRequest): Promise<NativeTask | undefined> {
  const { data } = await api.GET("/api/v1/storage/native-tasks");
  return (data ?? []).find(
    (task) => task.kind === request.kind && (task.storage_location_id ?? "") === (request.storageLocationId ?? "") && (task.repository_id ?? "") === (request.repositoryId ?? ""),
  );
}

export async function readTask(id: string): Promise<NativeTask> {
  const { data, error } = await api.GET("/api/v1/storage/native-tasks/{id}", { params: { path: { id } } });
  if (!data) throw error ?? new Error("native task failed");
  return data;
}

/** Answers what the Server found about the folder. */
export async function resolveTask(id: string, resolution: NativeResolution, acknowledgedRisks?: readonly string[]): Promise<NativeTask> {
  const { data, error } = await api.POST("/api/v1/storage/native-tasks/{id}/resolve", {
    params: { path: { id } },
    body: { resolution, acknowledged_risks: acknowledgedRisks ? [...acknowledgedRisks] : undefined },
  });
  if (!data) throw error ?? new Error("resolve failed");
  return data;
}

export async function cancelTask(id: string): Promise<void> {
  const { response, error } = await api.POST("/api/v1/storage/native-tasks/{id}/cancel", { params: { path: { id } } });
  if (!response.ok) throw error ?? new Error("cancel failed");
}
