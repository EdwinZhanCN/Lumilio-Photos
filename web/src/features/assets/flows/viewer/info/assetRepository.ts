import type { Asset } from "@/lib/http-commons";

/**
 * Where an Asset lives: its Repository and the path inside it. The asset DTO
 * does not carry either today, so both read as unavailable and the panel
 * draws a dash. Recorded in the backend backlog.
 */
export interface AssetPlacement {
  repository: string | null;
  path: string | null;
}

export function readAssetPlacement(_asset: Asset): AssetPlacement {
  return { repository: null, path: null };
}
