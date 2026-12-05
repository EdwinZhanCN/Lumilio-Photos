import { assetUrls } from "@/lib/assets/assetUrls";

/** The thumbnail address of an avatar asset, or nothing for initials. */
export function avatarSrc(assetId?: string | null): string | undefined {
  return assetId ? assetUrls.getThumbnailUrl(assetId, "medium") : undefined;
}
