// The info panel's edits (web/'s useAssetEdits and useAssetTags): rating and
// description, and the asset's tags (manual ones removable).
import type { components } from "lumilio-api";
import { libraryChanged } from "../../../lib/libraryVersion";
import { api } from "../../../lib/session";

export type AssetTag = components["schemas"]["AssetTagDTO"];
/** asset_tags.source of a tag added by hand; the rest (ai, zeroshot, ...) are read-only. */
export const isManualTag = (tag: AssetTag) => tag.source === "user";

const ok = <T>(result: { response: Response; error?: unknown; data?: T }) => {
  if (!result.response.ok) throw result.error ?? new Error("request failed");
  return result.data as T;
};

export async function updateRating(id: string, rating: number) {
  ok(await api.PUT("/api/v1/assets/{id}/rating", { params: { path: { id } }, body: { rating } }));
}
export async function updateDescription(id: string, description: string) {
  ok(await api.PUT("/api/v1/assets/{id}/description", { params: { path: { id } }, body: { description } }));
}
export async function setLike(id: string, liked: boolean) {
  ok(await api.PUT("/api/v1/assets/{id}/like", { params: { path: { id } }, body: { liked } }));
}
export async function loadTags(id: string): Promise<AssetTag[]> {
  return ok<{ tags?: AssetTag[] }>(await api.GET("/api/v1/assets/{id}/tags", { params: { path: { id } } }))?.tags ?? [];
}
export async function addTag(id: string, tagName: string) {
  ok(await api.POST("/api/v1/assets/{id}/tags", { params: { path: { id } }, body: { tag_name: tagName } }));
}
export async function removeTag(id: string, tagId: number) {
  ok(await api.DELETE("/api/v1/assets/{id}/tags/{tagId}", { params: { path: { id, tagId } } }));
}

export type AssetPlacement = components["schemas"]["AssetPlacementDTO"];
/** The Repository the asset's file is in and its path there; null when no file is the asset's any more. */
export async function loadPlacement(id: string): Promise<AssetPlacement | null> {
  return ok(await api.GET("/api/v1/assets/{id}", { params: { path: { id } } })).placement ?? null;
}

export type AssetRegion = components["schemas"]["LumenAssetRegionDTO"];
/** The subjects of the map of meaning that the asset is in, the outermost first. */
export async function loadRegions(id: string): Promise<AssetRegion[]> {
  return ok(await api.GET("/api/v1/lumen/map/assets/{id}/regions", { params: { path: { id } } })).regions;
}

/** web/'s deleteAsset: the asset moves to the Trash (`DELETE /api/v1/assets/{id}`). */
export async function deleteAsset(id: string) {
  ok(await api.DELETE("/api/v1/assets/{id}", { params: { path: { id } } }));
  libraryChanged();
}
