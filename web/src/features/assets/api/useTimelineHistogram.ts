import type { AssetBrowseConstraint } from "../model/filter";

/** Assets counted in one calendar month: `month` is `YYYY-MM`. */
export interface TimelineBucket {
  month: string;
  count: number;
}

export type TimelineHistogram =
  | { status: "unavailable" }
  | { status: "ready"; buckets: TimelineBucket[] };

export interface TimelineScope {
  /** The page constraint merged with the person's filter and the Repository scope. */
  filter: AssetBrowseConstraint;
}

const UNAVAILABLE: TimelineHistogram = { status: "unavailable" };

/**
 * Asset counts per month for the current scope and filter, which the time
 * ruler draws as one hairline per month.
 *
 * The Server exposes no such endpoint today (`/api/v1/stats` only has the
 * month of the year across all years, and `daily-activity` ignores the
 * filter), so this adapter reports the fact as unavailable and the ruler
 * falls back to year labels taken from the assets the wall has loaded. When an
 * endpoint exists, only this hook changes.
 */
export function useTimelineHistogram(_scope: TimelineScope): TimelineHistogram {
  return UNAVAILABLE;
}
