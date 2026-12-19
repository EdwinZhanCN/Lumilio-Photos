// Studio: develop an asset (the frozen develop shader as a ShaderEffect).
export { StudioPage } from "./StudioPage";
export const studioPath = (assetId: string) => `/studio?assetId=${encodeURIComponent(assetId)}`;
export { clearRecentEdits, readRecentEdits, type RecentEditRecord } from "./recentEdits";
