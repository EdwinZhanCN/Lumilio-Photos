// web/'s useTagAssetCount: the number of assets one tag holds, for the
// header of its page. The Server has no single-tag summary, so this reads
// the search result and picks the exact name and source.
import { computed } from "nsh";
import { onLibraryChange } from "../../../lib/libraryVersion";
import { browseRepositoryId } from "../../../lib/preferences";
import { api, bounded } from "../../../lib/session";

export async function tagAssetCount(tagName: string, source: string | undefined, repositoryId?: string, signal?: AbortSignal): Promise<number> {
  const { data, error } = await api.GET("/api/v1/assets/tag-summaries", {
    params: { query: { repository_id: repositoryId, source: source || undefined, q: tagName, limit: 50 } },
    signal: signal && bounded(signal),
  } as never);
  if (!data) throw error ?? new Error("tag summaries failed");
  const tags = (data as { tags?: { tag_name: string; source?: string; asset_count?: number }[] }).tags ?? [];
  return tags.find((tag) => tag.tag_name === tagName && (!source || tag.source === source))?.asset_count ?? 0;
}

/**
 * The count of a tag's page header (a tag's, a classifier's), keyed on the
 * browse scope as web/'s useTagAssetCount: `undefined` while it loads or
 * after it failed. A new scope aborts the load it replaces, so an older
 * scope's count never lands over the newer one's. Call it in the page's body.
 */
export function useTagAssetCount(tagName: string, source: string | undefined): () => number | undefined {
  const count = computed(async ({ signal }) => {
    const scope = browseRepositoryId() ?? undefined;
    return { scope, assets: await tagAssetCount(tagName, source, scope, signal) };
  });
  onLibraryChange(count.refetch);
  return () => (count.state() !== "errored" && count()?.scope === (browseRepositoryId() ?? undefined) ? count()?.assets : undefined);
}
