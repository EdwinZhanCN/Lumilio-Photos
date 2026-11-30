export { useRecentEdits, type RecentEdits } from "./state/useRecentEdits";
export type { RecentEditRecord } from "./state/recentEdits";

/** The URL that opens an asset in Studio; the viewer's Edit action links here. */
export function studioPath(assetId: string): string {
  return `/studio?assetId=${encodeURIComponent(assetId)}`;
}
