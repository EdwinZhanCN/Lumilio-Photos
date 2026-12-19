// Bulk asset actions (web/'s useBulkAssetActions and downloadAssets): rating
// and liked per asset, downloads of the originals (more than ten as the
// Server's archive).
import { assetUrls, refreshMediaToken, type Asset } from "../../lib/assets";
import { api, session } from "../../lib/session";
import { download, downloadPost } from "../../platform/download";

export async function setRating(assetIds: string[], rating: number): Promise<void> {
  await Promise.all(
    assetIds.map(async (id) => {
      const { response, error } = await api.PUT("/api/v1/assets/{id}/rating", { params: { path: { id } }, body: { rating } });
      if (!response.ok) throw error ?? new Error("rating failed");
    }),
  );
}

export async function setLiked(assetIds: string[], liked: boolean): Promise<void> {
  await Promise.all(
    assetIds.map(async (id) => {
      const { response, error } = await api.PUT("/api/v1/assets/{id}/like", { params: { path: { id } }, body: { liked } });
      if (!response.ok) throw error ?? new Error("like failed");
    }),
  );
}

/** web/'s downloadAssets: up to ten originals one by one, more as one archive. */
export async function downloadAssets(assetIds: string[], assets: Asset[] = []): Promise<void> {
  if (assetIds.length === 0) return;
  await refreshMediaToken();
  if (assetIds.length > 10) {
    await downloadPost(`${session.origin}/api/v1/assets/download`, { asset_ids: assetIds }, session.authHeaders(), "lumilio-assets.zip");
    return;
  }
  for (const id of assetIds) {
    const asset = assets.find((candidate) => candidate.asset_id === id);
    await download(assetUrls.original(id), asset?.original_filename ?? `asset-${id}`);
    await new Promise((resolve) => setTimeout(resolve, 300));
  }
}

export interface AlbumOption {
  album_id: number;
  album_name: string;
  asset_count: number;
}

export async function loadAlbums(): Promise<AlbumOption[]> {
  const { data } = await api.GET("/api/v1/albums", { params: { query: { limit: 100 } } });
  return ((data as { albums?: AlbumOption[] } | undefined)?.albums ?? []).filter((album) => typeof album.album_id === "number");
}

/** web/'s bulkAddToAlbum: each asset joins the album. */
export async function addToAlbum(albumId: number, assetIds: string[]): Promise<void> {
  await Promise.all(
    assetIds.map(async (assetId) => {
      const { response, error } = await api.POST("/api/v1/albums/{id}/assets/{assetId}", { params: { path: { id: albumId, assetId } }, body: {} as never });
      if (!response.ok) throw error ?? new Error("add to album failed");
    }),
  );
}

/** web/'s bulkAddTags: every tag on every asset, names trimmed and unique. */
export async function addTags(assetIds: string[], tagNames: string[]): Promise<void> {
  const names = [...new Set(tagNames.map((name) => name.trim()).filter(Boolean))];
  await Promise.all(
    assetIds.flatMap((id) =>
      names.map(async (tag_name) => {
        const { response, error } = await api.POST("/api/v1/assets/{id}/tags", { params: { path: { id } }, body: { tag_name } });
        if (!response.ok) throw error ?? new Error("add tag failed");
      }),
    ),
  );
}

/** web/'s createStack: the selected assets become one manual stack. */
export async function stackAssets(assetIds: string[]): Promise<void> {
  const { response, error } = await api.POST("/api/v1/assets/stacks", { body: { asset_ids: assetIds } });
  if (!response.ok) throw error ?? new Error("stack failed");
}
