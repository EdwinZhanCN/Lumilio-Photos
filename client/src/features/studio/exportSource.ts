// Where an export reads its photo from.
import { assetUrls, type Asset } from "../../lib/assets";

/** Photos that crates/studio-export cannot decode, and of browsers only some. */
const SERVER_DECODED = new Set(["image/heic", "image/heif", "image/avif", "image/jxl", "image/tiff"]);

/**
 * The original, or for a format only the Server decodes everywhere its PNG of
 * it: every pixel at full size, upright, with the original's colour profile
 * and EXIF.
 */
export function exportSource(asset: Pick<Asset, "asset_id" | "mime_type">): string {
  return SERVER_DECODED.has(asset.mime_type) ? assetUrls.export(asset.asset_id, { format: "png" }) : assetUrls.original(asset.asset_id);
}
