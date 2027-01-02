// The Server's list of the assets with a saved Studio edit, the last edited
// first: what Utilities counts and the Edited page shows.
import { api } from "../../../lib/session";

export type EditedAsset = { asset_id: string; original_filename: string; edited_at: string };
export type EditedAssets = { assets: EditedAsset[]; total: number };

/** One page of the list in a Repository, or in all of them. */
export async function loadEdited(repositoryId: string | undefined, offset: number, limit: number): Promise<EditedAssets> {
  const { data, error } = await api.GET("/api/v1/assets/edited", { params: { query: { repository_id: repositoryId, limit, offset } } });
  if (!data) throw error;
  return { assets: data.assets ?? [], total: data.total };
}
