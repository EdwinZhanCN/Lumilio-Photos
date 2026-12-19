import type { Asset } from "../../../lib/assets";
import type { BrowseGroup, SortByType } from "../types";
import { getBrowseItemAsset } from "./browseItems";

/** Assets counted in one calendar month (`YYYY-MM`) with its browse-list offset. */
export interface MonthCount {
  month: string;
  count: number;
  offset?: number;
}

export interface TimelineMonthCell {
  month: string;
  year: number;
  monthNumber: number;
  count: number;
  offset: number;
}

export interface TimelineYearRow {
  year: number;
  total: number;
  activeMonths: number;
  /** Always 12 slots (index 0 = January .. index 11 = December). */
  months: Array<TimelineMonthCell | null>;
}

export interface TimelineMatrixModel {
  rows: TimelineYearRow[];
  maxCount: number;
  totalAssets: number;
  minYear: number;
  maxYear: number;
  latest: TimelineMonthCell | null;
}

export type TimelineDensityLevel = 0 | 1 | 2 | 3 | 4;

export interface MeasuredSection {
  /** Distance of the section's top from the top of the scrolled content, in px. */
  top: number;
  /** `YYYY-MM` of the section, when known. */
  month: string | null;
}

const pad = (value: number) => String(value).padStart(2, "0");

/** The calendar month an asset belongs to in the order the wall is sorted by. */
export function assetMonth(
  asset: Asset,
  sortBy: SortByType,
): { year: number; month: number } | null {
  const raw =
    sortBy === "recently_added" ? asset.upload_time : (asset.taken_time ?? asset.upload_time);
  if (!raw) return null;
  const time = new Date(raw).getTime();
  if (Number.isNaN(time)) return null;
  const offset = sortBy === "date_captured" ? asset.capture_offset_minutes : undefined;
  if (typeof offset === "number") {
    const shifted = new Date(time + offset * 60_000);
    return { year: shifted.getUTCFullYear(), month: shifted.getUTCMonth() + 1 };
  }
  const local = new Date(time);
  return { year: local.getFullYear(), month: local.getMonth() + 1 };
}

/** `YYYY-MM` of a wall group, from its first asset; null when the group has no dated asset. */
export function groupMonthKey(group: BrowseGroup, sortBy: SortByType): string | null {
  for (const item of group.items) {
    const month = assetMonth(getBrowseItemAsset(item), sortBy);
    if (month) return `${String(month.year).padStart(4, "0")}-${pad(month.month)}`;
  }
  return null;
}

export function yearOfMonthKey(month: string): number {
  return Number(month.slice(0, 4));
}

export function parseMonthKey(month: string): { year: number; monthNumber: number } | null {
  const match = /^(\d{4})-(\d{2})$/.exec(month);
  if (!match) return null;
  const year = Number(match[1]);
  const monthNumber = Number(match[2]);
  if (!Number.isInteger(year) || monthNumber < 1 || monthNumber > 12) return null;
  return { year, monthNumber };
}

/**
 * Organizes monthly timeline buckets into a newest-first Year x 12-Month
 * matrix so every year in the collection is scannable without vertical
 * label collisions.
 */
export function groupTimelineByYear(buckets: readonly MonthCount[]): TimelineMatrixModel {
  const byYear = new Map<number, TimelineYearRow>();
  let maxCount = 0;
  let totalAssets = 0;
  let latest: TimelineMonthCell | null = null;

  for (const bucket of buckets) {
    if (bucket.count <= 0) continue;
    const parsed = parseMonthKey(bucket.month);
    if (!parsed) continue;
    const cell: TimelineMonthCell = {
      month: bucket.month,
      year: parsed.year,
      monthNumber: parsed.monthNumber,
      count: bucket.count,
      offset: typeof bucket.offset === "number" && bucket.offset >= 0 ? bucket.offset : 0,
    };
    if (!latest || cell.month > latest.month) {
      latest = cell;
    }
    maxCount = Math.max(maxCount, cell.count);
    totalAssets += cell.count;

    let row = byYear.get(parsed.year);
    if (!row) {
      row = {
        year: parsed.year,
        total: 0,
        activeMonths: 0,
        months: Array.from({ length: 12 }, () => null),
      };
      byYear.set(parsed.year, row);
    }
    row.months[parsed.monthNumber - 1] = cell;
    row.total += cell.count;
    row.activeMonths += 1;
  }

  const rows = Array.from(byYear.values()).toSorted((a, b) => b.year - a.year);
  return {
    rows,
    maxCount,
    totalAssets,
    minYear: rows.at(-1)?.year ?? 0,
    maxYear: rows[0]?.year ?? 0,
    latest,
  };
}

/**
 * Maps a month's count to one of four perceptual density levels (1..4) via a
 * square-root curve so sparser older months remain readable beside peak trips.
 */
export function timelineDensityLevel(count: number, maxCount: number): TimelineDensityLevel {
  if (count <= 0 || maxCount <= 0) return 0;
  const ratio = Math.sqrt(count / maxCount);
  if (ratio >= 0.78) return 4;
  if (ratio >= 0.52) return 3;
  if (ratio >= 0.28) return 2;
  return 1;
}

/** The section that holds a scroll offset: the last one that starts at or above it. */
export function sectionAtOffset<Section extends { top: number }>(
  sections: readonly Section[],
  offset: number,
): Section | undefined {
  let found: Section | undefined;
  for (const section of sections) {
    if (section.top <= offset + 1) found = section;
    else break;
  }
  return found ?? sections[0];
}
