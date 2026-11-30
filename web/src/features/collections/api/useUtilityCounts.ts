import { useQueries } from "@tanstack/react-query";
import { $api } from "@/lib/http-commons/queryClient";
import { UTILITY_CLASSIFIERS, type UtilityClassifierSlug } from "../model/utilityClassifiers";

/** `null` means the Server has not told us (loading or unavailable): drawn as a dash. */
export type UtilityCount = number | null;

export interface UtilityCounts {
  /** Pending duplicate sets. */
  duplicates: UtilityCount;
  /** Active shared links. */
  sharedLinks: UtilityCount;
  /** Assets the classifier tagged, per view. */
  classifiers: Record<UtilityClassifierSlug, UtilityCount>;
}

/**
 * The counts the Utilities rows show. Only what the API provides: Edited and
 * Insights have no count today, so their rows draw a dash.
 */
export function useUtilityCounts(repositoryId?: string): UtilityCounts {
  const duplicates = $api.useQuery("get", "/api/v1/duplicates/summary", {
    params: { query: repositoryId ? { repository_id: repositoryId } : {} },
  });
  const shareLinks = $api.useQuery("get", "/api/v1/share-links", {});
  const classifierQueries = useQueries({
    queries: UTILITY_CLASSIFIERS.map((classifier) =>
      $api.queryOptions("get", "/api/v1/assets/tag-summaries", {
        params: {
          query: {
            repository_id: repositoryId,
            source: "zeroshot",
            q: classifier.tagName,
            limit: 20,
          },
        },
      }),
    ),
  });

  const classifiers = {} as Record<UtilityClassifierSlug, UtilityCount>;
  UTILITY_CLASSIFIERS.forEach((classifier, index) => {
    const tags = classifierQueries[index]?.data?.tags;
    classifiers[classifier.slug] = tags
      ? (tags.find((tag) => tag.tag_name === classifier.tagName)?.asset_count ?? 0)
      : null;
  });

  return {
    duplicates: duplicates.data ? (duplicates.data.pending_groups ?? 0) : null,
    sharedLinks: shareLinks.data
      ? (shareLinks.data.items ?? []).filter((link) => link.status === "active").length
      : null,
    classifiers,
  };
}
