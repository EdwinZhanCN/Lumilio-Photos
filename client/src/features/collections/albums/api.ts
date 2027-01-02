// Albums (web/'s useAlbums and the album mutations).
import type { components } from "lumilio-api";
import { api } from "../../../lib/session";

export type Album = components["schemas"]["GetAlbumResponseDTO"];
export const ALBUMS_PAGE = 60;

export async function listAlbums(offset: number, repositoryId?: string, limit = ALBUMS_PAGE): Promise<{ albums: Album[]; total: number }> {
  const { data, error } = await api.GET("/api/v1/albums", { params: { query: { limit: Math.min(limit, 100), offset, repository_id: repositoryId } } as never });
  if (!data) throw error ?? new Error("albums failed");
  const page = data as { albums?: Album[]; total?: number };
  return { albums: page.albums ?? [], total: page.total ?? 0 };
}

export async function getAlbum(id: number): Promise<Album> {
  const { data, error } = await api.GET("/api/v1/albums/{id}", { params: { path: { id } } });
  if (!data) throw error ?? new Error("album failed");
  return data as Album;
}

export type AlbumFields = { album_name: string; description: string; album_type?: string; cover_asset_id?: string };

export async function createAlbum(fields: AlbumFields): Promise<Album> {
  const { data, error } = await api.POST("/api/v1/albums", { body: fields as never });
  if (!data) throw error ?? new Error("create failed");
  return data as Album;
}

export async function updateAlbum(id: number, fields: AlbumFields): Promise<void> {
  const { response, error } = await api.PUT("/api/v1/albums/{id}", { params: { path: { id } }, body: fields as never });
  if (!response.ok) throw error;
}

export async function deleteAlbum(id: number): Promise<void> {
  const { response, error } = await api.DELETE("/api/v1/albums/{id}", { params: { path: { id } } });
  if (!response.ok) throw error;
}

/** web/'s Run field guide recognition: queues the album's assets for BioCLIP; resolves how many were queued. */
export async function rebuildFieldGuide(id: number): Promise<number> {
  const { data, error } = await api.POST("/api/v1/albums/{id}/bioclip/rebuild", { params: { path: { id } } });
  if (!data) throw error ?? new Error("rebuild failed");
  return (data as { queued_assets?: number }).queued_assets ?? 0;
}

/** web/'s removeFromAlbum bulk action: each asset leaves the album. */
export async function removeFromAlbum(id: number, assetIds: string[]): Promise<void> {
  await Promise.all(
    assetIds.map(async (assetId) => {
      const { response, error } = await api.DELETE("/api/v1/albums/{id}/assets/{assetId}", { params: { path: { id, assetId } } });
      if (!response.ok) throw error ?? new Error("remove failed");
    }),
  );
}
