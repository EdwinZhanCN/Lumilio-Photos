// The time jump's histogram (web/'s useTimelineHistogram): assets per calendar
// month with each month's 0-based offset in the list, for the scope, filter
// and sort the wall shows.
import type { components } from "lumilio-api";
import { api } from "../../lib/session";
import type { BrowseQuery } from "./browse";
import { getViewerTimeZone } from "./model/assetGroups";

export interface TimelineBucket {
  month: string;
  count: number;
  offset: number;
}

export async function loadTimelineHistogram(query: BrowseQuery): Promise<{ buckets: TimelineBucket[]; totalVisible: number } | null> {
  const { data } = await api.POST("/api/v1/assets/timeline", {
    body: { filter: query.filter, sort_by: query.sortBy ?? "date_captured", stack_mode: "collapsed", viewer_timezone: getViewerTimeZone() },
  });
  const body = data as components["schemas"]["AssetTimelineResponseDTO"] | undefined;
  if (!body) return null;
  const buckets: TimelineBucket[] = [];
  for (const item of body.buckets ?? []) {
    if (!item.month || typeof item.count !== "number" || item.count <= 0) continue;
    buckets.push({ month: item.month, count: item.count, offset: typeof item.offset === "number" && item.offset >= 0 ? item.offset : 0 });
  }
  return { buckets, totalVisible: body.total_visible };
}
