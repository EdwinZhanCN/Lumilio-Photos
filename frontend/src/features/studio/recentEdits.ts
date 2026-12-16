// Copied from web/src/features/studio/state/recentEdits.ts (contract 1), on
// nsh's Storage (localStorage on the web, the app's store natively), so the
// reads and writes are async. The assets last opened or saved in Studio, for
// Utilities' Edited view: this device's own list, not the Server's record of
// sidecars.
import { Storage } from "nsh";

export const STUDIO_RECENT_EDITS_KEY = "lumilio.studio.recent_edits.v1";
const MAX_RECENT = 12;

export interface RecentEditRecord {
  assetId: string;
  name: string;
  width: number | null;
  height: number | null;
  editedAt: string;
}

export function parseRecentEdits(raw: string | null): RecentEditRecord[] {
  if (!raw) return [];
  try {
    const parsed = JSON.parse(raw) as unknown;
    if (!Array.isArray(parsed)) return [];
    return parsed
      .filter((item): item is RecentEditRecord => {
        if (typeof item !== "object" || item === null) return false;
        const r = item as Record<string, unknown>;
        return typeof r.assetId === "string" && typeof r.editedAt === "string";
      })
      .sort((a, b) => b.editedAt.localeCompare(a.editedAt));
  } catch {
    return [];
  }
}

export async function readRecentEdits(): Promise<RecentEditRecord[]> {
  try {
    return parseRecentEdits(await Storage.getItem(STUDIO_RECENT_EDITS_KEY));
  } catch {
    return [];
  }
}

/** The list with `record` first (now), at most 12, one entry per asset. */
export function withRecentEdit(existing: RecentEditRecord[], record: Omit<RecentEditRecord, "editedAt">, now = new Date()): RecentEditRecord[] {
  return [{ ...record, editedAt: now.toISOString() }, ...existing.filter((item) => item.assetId !== record.assetId)].slice(0, MAX_RECENT);
}

export async function recordRecentEdit(record: Omit<RecentEditRecord, "editedAt">): Promise<void> {
  try {
    await Storage.setItem(STUDIO_RECENT_EDITS_KEY, JSON.stringify(withRecentEdit(await readRecentEdits(), record)));
  } catch {
    // Recent edits are a convenience; a blocked store only means none are remembered.
  }
}

export async function clearRecentEdits(): Promise<void> {
  try {
    await Storage.removeItem(STUDIO_RECENT_EDITS_KEY);
  } catch {
    // Nothing to clear when the store is unavailable.
  }
}
