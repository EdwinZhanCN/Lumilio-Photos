import { useMemo } from "react";
import { $api } from "@/lib/http-commons/queryClient";
import type { components } from "@/lib/http-commons/schema.d.ts";
import { getViewerTimeZone } from "../model/assetGroups";
import type { AssetBrowseConstraint } from "../model/filter";
import type { AssetMediaType, SortByType } from "../types";
import { DEFAULT_ASSET_TYPES, buildAssetApiFilter, normalizeAssetSort } from "./assetViewModel";

type AssetTimelineRequest = components["schemas"]["AssetTimelineRequestDTO"];

/** Assets counted in one calendar month (`YYYY-MM`) with its 0-based list offset. */
export interface TimelineBucket {
  month: string;
  count: number;
  offset: number;
}

export type TimelineHistogram =
  | { status: "unavailable" }
  | { status: "ready"; buckets: TimelineBucket[]; totalVisible: number };

export interface TimelineScope {
  /** The page constraint merged with the person's filter and the Repository scope. */
  filter: AssetBrowseConstraint;
  /** Active sort order for the browse wall. */
  sortBy?: SortByType;
  /** Media kinds included when no explicit type filter narrows the view. */
  types?: AssetMediaType[];
  /** Disabled when browsing search results or frozen agent pins. */
  disabled?: boolean;
}

const UNAVAILABLE: TimelineHistogram = { status: "unavailable" };

/**
 * Monthly asset counts and browse-list offsets for the current scope, filter,
 * and sort order. Powers the toolbar time-jump heatmap matrix so every year in
 * the library is reachable immediately without preloading intermediate pages.
 */
export function useTimelineHistogram({
  filter,
  sortBy = "date_captured",
  types = DEFAULT_ASSET_TYPES,
  disabled = false,
}: TimelineScope): TimelineHistogram {
  const viewerTimeZone = useMemo(() => getViewerTimeZone(), []);
  const apiFilter = useMemo(() => buildAssetApiFilter({ types, filter }, filter), [filter, types]);
  const body = useMemo<AssetTimelineRequest>(
    () => ({
      filter: apiFilter,
      sort_by: normalizeAssetSort(sortBy),
      stack_mode: "collapsed",
      viewer_timezone: viewerTimeZone,
    }),
    [apiFilter, sortBy, viewerTimeZone],
  );

  const query = $api.useQuery(
    "post",
    "/api/v1/assets/timeline",
    { body },
    {
      enabled: !disabled,
      staleTime: 30_000,
      gcTime: 2 * 60 * 1000,
    },
  );

  return useMemo<TimelineHistogram>(() => {
    if (disabled || !query.data) return UNAVAILABLE;
    const rawBuckets = query.data.buckets ?? [];
    const buckets: TimelineBucket[] = [];
    for (const item of rawBuckets) {
      if (!item.month || typeof item.count !== "number" || item.count <= 0) continue;
      buckets.push({
        month: item.month,
        count: item.count,
        offset: typeof item.offset === "number" && item.offset >= 0 ? item.offset : 0,
      });
    }
    if (buckets.length === 0) return UNAVAILABLE;
    return {
      status: "ready",
      buckets,
      totalVisible:
        typeof query.data.total_visible === "number"
          ? query.data.total_visible
          : buckets.reduce((sum, bucket) => sum + bucket.count, 0),
    };
  }, [disabled, query.data]);
}
