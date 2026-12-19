// web/'s widget format helpers (modules/widgets/format.ts): full grouped
// counts, a year-span label, and a type count tolerant of the facet's casing.
import type { components } from "lumilio-api";

type Facets = components["schemas"]["AgentRefFacetsDTO"];

export const fmt = (value: number | undefined, locale?: string) => (value ?? 0).toLocaleString(locale);

const year = (iso?: string) => (iso ? String(iso).slice(0, 4) : "");

/** "2023" or "2023–2025"; empty when absent. */
export function dateRangeLabel(range: Facets["date_range"] | undefined): string {
  if (!range?.from || !range?.to) return "";
  const a = year(range.from);
  const b = year(range.to);
  if (!a || !b) return "";
  return a === b ? a : `${a}–${b}`;
}

const IMAGE_KEYS = new Set(["image", "photo"]);
export function typeCount(types: Facets["types"] | undefined, kind: "image" | "video"): number {
  if (!types) return 0;
  let total = 0;
  for (const [key, value] of Object.entries(types)) {
    const k = key.toLowerCase();
    if (kind === "image" ? IMAGE_KEYS.has(k) : k === "video") total += (value as number) ?? 0;
  }
  return total;
}

/** `+N` a live set has gained since it was pinned. */
export const widgetDelta = (data: { mode: "live" | "frozen"; count: number; liveCount?: number }) => (data.mode !== "live" || data.liveCount == null ? 0 : Math.max(0, data.liveCount - data.count));
