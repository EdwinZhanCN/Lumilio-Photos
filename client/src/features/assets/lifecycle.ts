// Asset lifecycle commands (web/'s useAssetLifecycle): Trash and restore are
// reversible and run at once; deleting permanently and emptying the Trash are
// irreversible and confirmed by the caller first. Each tells the app that the
// library changed.
import type { components } from "lumilio-api";
import { libraryChanged } from "../../lib/libraryVersion";
import { api } from "../../lib/session";

type RestoreResponse = components["schemas"]["AssetLifecycleResultDTO"];

const fail = (error: unknown): never => {
  throw error ?? new Error("lifecycle action failed");
};

export async function trashAssets(assetIds: string[]): Promise<void> {
  const { error, response } = await api.POST("/api/v1/assets/trash", { body: { asset_ids: assetIds } });
  if (!response.ok) fail(error);
  libraryChanged();
}

export async function restoreAssets(assetIds: string[]): Promise<RestoreResponse | undefined> {
  const { data, error, response } = await api.POST("/api/v1/assets/restore", { body: { asset_ids: assetIds } });
  if (!response.ok) fail(error);
  libraryChanged();
  return data as RestoreResponse | undefined;
}

export async function deleteAssetsPermanently(assetIds: string[]): Promise<void> {
  const { error, response } = await api.POST("/api/v1/assets/delete-permanently", { body: { asset_ids: assetIds, confirm: true } });
  if (!response.ok) fail(error);
  libraryChanged();
}

export async function emptyTrash(repositoryId?: string): Promise<void> {
  const { error, response } = await api.POST("/api/v1/assets/empty-trash", { body: { repository_id: repositoryId, confirm: true } });
  if (!response.ok) fail(error);
  libraryChanged();
}

/** web/'s removeMissing: the missing entries of the selection or of a whole Repository; no file is deleted. */
export async function removeMissing(target: { assetIds: string[] } | { repositoryId: string }): Promise<void> {
  const body = "assetIds" in target ? { asset_ids: target.assetIds, confirm: true } : { repository_id: target.repositoryId, confirm: true };
  const { error, response } = await api.POST("/api/v1/assets/remove-missing", { body } as never);
  if (!response.ok) fail(error);
  libraryChanged();
}
