export const STUDIO_RECENT_EDITS_KEY = "lumilio.studio.recent_edits.v1";
const MAX_RECENT = 12;

export interface RecentEditRecord {
  assetId: string;
  name: string;
  width: number | null;
  height: number | null;
  editedAt: string;
}

function parse(raw: string | null): RecentEditRecord[] {
  if (!raw) return [];
  try {
    const parsed = JSON.parse(raw) as unknown;
    if (!Array.isArray(parsed)) return [];
    return parsed.filter((item): item is RecentEditRecord => {
      if (typeof item !== "object" || item === null) return false;
      const r = item as Record<string, unknown>;
      return typeof r.assetId === "string" && typeof r.editedAt === "string";
    });
  } catch {
    return [];
  }
}

export function readRecentEdits(): RecentEditRecord[] {
  try {
    return parse(localStorage.getItem(STUDIO_RECENT_EDITS_KEY)).sort((a, b) =>
      b.editedAt.localeCompare(a.editedAt),
    );
  } catch {
    return [];
  }
}

export function recordRecentEdit(record: Omit<RecentEditRecord, "editedAt">): RecentEditRecord[] {
  const existing = readRecentEdits().filter((item) => item.assetId !== record.assetId);
  const next: RecentEditRecord[] = [
    { ...record, editedAt: new Date().toISOString() },
    ...existing,
  ].slice(0, MAX_RECENT);
  try {
    localStorage.setItem(STUDIO_RECENT_EDITS_KEY, JSON.stringify(next));
  } catch {
    // Recent edits are a convenience; a blocked store only means none are remembered.
  }
  return next;
}

export function clearRecentEdits(): void {
  try {
    localStorage.removeItem(STUDIO_RECENT_EDITS_KEY);
  } catch {
    // Nothing to clear when the store is unavailable.
  }
}
