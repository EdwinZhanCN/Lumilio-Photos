import type { Asset } from "@/lib/assets/types";

/**
 * The soft field of its own colours a new asset shows before its thumbnail
 * exists. The Server computes it at ingest and delivers it with the asset
 * list; nothing is decoded from the picture in the browser.
 *
 * The asset DTO carries no colour placeholder yet, so this is unavailable and
 * the tile is a neutral `bg-bg-sunken` field that fades to the picture once.
 * When the DTO gains a field, this is the only function that changes: return
 * a CSS colour (or a gradient built from the decoded hash) for the tile.
 */
export function assetPlaceholderColor(_asset: Asset): string | undefined {
  return undefined;
}
