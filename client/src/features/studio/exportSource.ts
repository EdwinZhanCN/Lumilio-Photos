// Where an export reads its photo from.
import { platform } from "nsh";
import { assetUrls, type Asset } from "../../lib/assets";

/** Photos that crates/studio-export cannot decode, and of browsers only some. */
const SERVER_DECODED = new Set(["image/heic", "image/heif", "image/avif", "image/jxl", "image/tiff"]);

/**
 * The original, or for a format not every exporter decodes the Server's PNG of
 * it: every pixel at full size, upright, with the original's ICC profile and,
 * but for a TIFF, its EXIF. Every browser decodes an AVIF, and reads the
 * colours of one without an ICC profile, which the Server does not.
 */
export function exportSource(asset: Pick<Asset, "asset_id" | "mime_type">): string {
  const byServer = SERVER_DECODED.has(asset.mime_type) && !(platform.os === "web" && asset.mime_type === "image/avif");
  return byServer ? assetUrls.export(asset.asset_id, { format: "png" }) : assetUrls.original(asset.asset_id);
}
