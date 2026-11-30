import { $api } from "@/lib/http-commons/queryClient";
import type { components } from "@/lib/http-commons";

export type TagSummaryListResponse = components["schemas"]["dto.TagSummaryListResponseDTO"];

export interface UseTagSummariesOptions {
  repositoryId?: string;
  source?: string;
  query?: string;
  limit?: number;
  offset?: number;
  enabled?: boolean;
}

/**
 * Browsable tag vocabulary (manual and AI/system) with usage counts and
 * covers, for the Tags collection view. Distinct from the autocomplete-only
 * `/api/v1/assets/tags` used elsewhere for `@`-mentions.
 */
export function useTagSummaries({
  repositoryId,
  source,
  query,
  limit = 60,
  offset = 0,
  enabled = true,
}: UseTagSummariesOptions) {
  return $api.useQuery(
    "get",
    "/api/v1/assets/tag-summaries",
    {
      params: {
        query: {
          repository_id: repositoryId,
          source,
          q: query,
          limit,
          offset,
        },
      },
    },
    { enabled },
  );
}

/**
 * The number of assets one tag holds, for the header of its page. The Server
 * has no single-tag summary, so this reads the search result and picks the
 * exact name and source. `undefined` until it is known.
 */
export function useTagAssetCount(
  tagName: string | undefined,
  source: string | undefined,
  repositoryId?: string,
): number | undefined {
  const summaries = useTagSummaries({
    repositoryId,
    source: source || undefined,
    query: tagName,
    limit: 50,
    enabled: Boolean(tagName),
  });
  const match = summaries.data?.tags?.find(
    (tag) => tag.tag_name === tagName && (!source || tag.source === source),
  );
  if (!summaries.data) return undefined;
  return match?.asset_count ?? 0;
}
