// Bulk asset actions (web/'s useBulkAssetActions and downloadAssets): rating
// and liked per asset, downloads of the originals (more than ten as the
// Server's archive).
import { assetUrls, refreshMediaToken, type Asset } from "../../lib/assets";
import { downloadFile, downloadLinks, serverFile, type Downloader, type ServerFile } from "../../lib/download";
import { libraryChanged } from "../../lib/libraryVersion";
import { api } from "../../lib/session";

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

/** An asset's original, under its own name. */
export const originalFile = (id: string, asset?: Asset): ServerFile => ({
  name: asset?.original_filename ?? `asset-${id}`,
  async request() {
    await refreshMediaToken();
    return { url: assetUrls.original(id) };
  },
});

/** Downloads up to ten originals one by one, more as one archive. */
export async function downloadAssets(assetIds: string[], assets: Asset[] = []): Promise<Downloader> {
  if (assetIds.length === 0) return null;
  if (assetIds.length > 10) return downloadFile(serverFile("lumilio-assets.zip", "/api/v1/assets/download", { asset_ids: assetIds }));
  const byId = new Map(assets.map((asset) => [asset.asset_id, asset]));
  return downloadLinks(assetIds.map((id) => originalFile(id, byId.get(id))));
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

/** One of many assets joins an album; its caller says when the library changed. */
export async function joinAlbum(albumId: number, assetId: string): Promise<void> {
  const { response, error } = await api.POST("/api/v1/albums/{id}/assets/{assetId}", { params: { path: { id: albumId, assetId } }, body: {} as never });
  if (!response.ok) throw error ?? new Error("add to album failed");
}

/** web/'s bulkAddToAlbum: each asset joins the album. */
export async function addToAlbum(albumId: number, assetIds: string[]): Promise<void> {
  await Promise.all(assetIds.map((assetId) => joinAlbum(albumId, assetId)));
  libraryChanged();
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
  libraryChanged();
}

/** web/'s createStack: the selected assets become one manual stack. */
export async function stackAssets(assetIds: string[]): Promise<void> {
  const { response, error } = await api.POST("/api/v1/assets/stacks", { body: { asset_ids: assetIds } });
  if (!response.ok) throw error ?? new Error("stack failed");
  libraryChanged();
}
