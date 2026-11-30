import { assetUrls } from "@/lib/assets/assetUrls";
import type { EventSummary } from "./event";

/**
 * The frames of an Event's contact sheet, large frame first.
 *
 * Adapter: the Server returns one cover per Event today, so the sheet gets one
 * frame. When the list carries several representative assets chosen for spread
 * and quality, map them here and the contact sheet lays them out unchanged.
 */
export function eventFrames(event: Pick<EventSummary, "cover_asset_id">): string[] {
  return event.cover_asset_id ? [assetUrls.getThumbnailUrl(event.cover_asset_id, "medium")] : [];
}
