import type { Asset } from "@/lib/assets/types";
import type { BrowseGroup, SortByType } from "../types";
import { getBrowseItemAsset } from "./browseItems";

/** Assets counted in one calendar month: `month` is `YYYY-MM`. */
export interface MonthCount {
  month: string;
  count: number;
}

export interface RulerHairline {
  month: string;
  year: number;
  /** Position down the ruler, 0 (newest) to 1 (oldest). */
  at: number;
  /** Length relative to the busiest month, 0 to 1. */
  length: number;
  count: number;
}

export interface RulerYearMark {
  year: number;
  /** Position down the ruler, 0 to 1. */
  at: number;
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

/**
 * One hairline per month, newest first and evenly spaced, whose length is the
 * month's share of the busiest month.
 */
export function layoutHairlines(buckets: readonly MonthCount[]): RulerHairline[] {
  const months = buckets
    .filter((bucket) => bucket.count > 0)
    .toSorted((a, b) => (a.month < b.month ? 1 : a.month > b.month ? -1 : 0));
  if (months.length === 0) return [];
  const busiest = Math.max(...months.map((bucket) => bucket.count));
  const last = Math.max(1, months.length - 1);
  return months.map((bucket, index) => ({
    month: bucket.month,
    year: yearOfMonthKey(bucket.month),
    at: months.length === 1 ? 0 : index / last,
    length: bucket.count / busiest,
    count: bucket.count,
  }));
}

/** The first hairline of each year carries that year's label. */
export function yearMarksFromHairlines(hairlines: readonly RulerHairline[]): RulerYearMark[] {
  const marks: RulerYearMark[] = [];
  for (const hairline of hairlines) {
    if (marks.at(-1)?.year !== hairline.year) marks.push({ year: hairline.year, at: hairline.at });
  }
  return marks;
}

export interface MeasuredSection {
  /** Distance of the section's top from the top of the scrolled content, in px. */
  top: number;
  /** `YYYY-MM` of the section, when known. */
  month: string | null;
}

/**
 * Year labels from the sections the wall has loaded, positioned by where each
 * section sits in the scrolled content. This is the fallback while the Server
 * cannot say how many assets each month holds.
 */
export function yearMarksFromSections(
  sections: readonly MeasuredSection[],
  contentHeight: number,
): RulerYearMark[] {
  if (contentHeight <= 0) return [];
  const marks: RulerYearMark[] = [];
  for (const section of sections) {
    if (!section.month) continue;
    const year = yearOfMonthKey(section.month);
    if (marks.at(-1)?.year !== year) {
      marks.push({ year, at: Math.min(1, Math.max(0, section.top / contentHeight)) });
    }
  }
  return marks;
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
