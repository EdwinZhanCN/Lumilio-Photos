import { useState } from "react";
import { cx } from "@lumilio/ui";
import { assetUrls } from "@/lib/assets/assetUrls";

type MusicArtworkProps = {
  assetId?: string;
  alt: string;
  /**
   * `row` 32 px (tables), `dock` 40 px (player bar), `cover` fills its tile,
   * `album` 200 px (Music Album header), `now` fills the expanded player.
   */
  size?: "row" | "dock" | "cover" | "album" | "now";
  className?: string;
};

const sizeClasses = {
  row: "size-8",
  dock: "size-10",
  cover: "aspect-square w-full",
  album: "size-50 max-w-full",
  now: "aspect-square w-full",
} as const;

const thumbnail = {
  row: "small",
  dock: "small",
  cover: "medium",
  album: "large",
  now: "large",
} as const;

/**
 * The person's own artwork at 4 px radius. Without artwork (or when it fails
 * to load) the tile is an empty `bg-sunken` square of the same size: no icon
 * stands in for a picture.
 */
export default function MusicArtwork({ assetId, alt, size = "row", className }: MusicArtworkProps) {
  const [failedAsset, setFailedAsset] = useState<string>();
  const box = cx("shrink-0 rounded-sm bg-bg-sunken", sizeClasses[size], className);
  return assetId && failedAsset !== assetId ? (
    <img
      src={assetUrls.getThumbnailUrl(assetId, thumbnail[size])}
      loading="lazy"
      onError={() => setFailedAsset(assetId)}
      alt={alt}
      className={cx(box, "object-cover")}
    />
  ) : (
    <div
      className={box}
      role={alt ? "img" : undefined}
      aria-label={alt || undefined}
      aria-hidden={alt ? undefined : true}
    />
  );
}
