// Copied from web/src/features/assets/model/selectedLogicalMedia.ts (contract 1),
// with SelectedLogicalMedia from web/src/lib/assets/bulkActions.ts.
import type { BrowseItem } from "../types";

/** One selected wall item as the media items it stands for (web/'s bulk action context). */
export interface SelectedLogicalMedia {
  browse_item_id: string;
  media_item_ids: string[];
  representative_asset_ids: string[];
  complete: boolean;
}

export function toSelectedLogicalMedia(item: BrowseItem): SelectedLogicalMedia {
  if (item.type === "media_item") {
    return {
      browse_item_id: item.id,
      media_item_ids: [item.mediaItemId],
      representative_asset_ids: item.asset.asset_id ? [item.asset.asset_id] : [],
      complete: true,
    };
  }
  const mediaItemIDs = [...new Set(item.members.map((member) => member.mediaItemId))];
  const representativeAssetIDs = [
    ...new Set(item.members.map((member) => member.primaryAssetId).filter(Boolean)),
  ];
  return {
    browse_item_id: item.id,
    media_item_ids: mediaItemIDs,
    representative_asset_ids: representativeAssetIDs,
    complete: mediaItemIDs.length > 0 && item.assets.length >= mediaItemIDs.length,
  };
}
