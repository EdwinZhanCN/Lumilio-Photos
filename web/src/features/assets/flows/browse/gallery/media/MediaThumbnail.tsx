import React, { useCallback, useEffect, useRef, useState } from "react";
import { Check, TriangleAlert } from "lucide-react";
import { cx } from "@lumilio/ui";
import { formatDuration, getAssetAriaLabel, isAudio, isVideo } from "../../../../model/mediaTypes";
import { assetPlaceholderColor } from "../../../../model/assetPlaceholder";
import type { Asset } from "@/lib/assets/types";
import { useI18n } from "@/lib/i18n";
import MediaCompositionBadges from "./MediaCompositionBadges";
import type { MediaCompositionFacts } from "../../../../types";

interface MediaThumbnailProps {
  asset: Asset;
  thumbnailUrl?: string;
  className?: string;
  onClick?: (e: React.MouseEvent) => void;
  isSelected?: boolean;
  isSelectionMode?: boolean;
  /** Component facts of the logical media item this thumbnail stands for. */
  composition?: MediaCompositionFacts;
}

const MAX_RETRIES = 3;

/**
 * One tile of the wall. Square corners, no hover effect, no shadow.
 *
 * A tile is a quiet field until its picture arrives and the picture comes up
 * once (opacity only). A video shows its poster with the duration at the
 * bottom right. An audio asset shows its artwork as a square, or, without
 * artwork, its title and duration as text. An asset whose picture cannot be
 * loaded stays a neutral tile with a warning mark.
 */
const MediaThumbnail: React.FC<MediaThumbnailProps> = ({
  asset,
  thumbnailUrl,
  className,
  onClick,
  isSelected = false,
  isSelectionMode = false,
  composition,
}) => {
  const { t } = useI18n();
  const videoAsset = isVideo(asset);
  const audioAsset = isAudio(asset);
  const duration = formatDuration(asset.duration);
  const resolvedThumbnailUrl = thumbnailUrl?.trim();
  const placeholder = assetPlaceholderColor(asset);

  // Each failed load is retried after an exponential delay with a cache-busting
  // parameter; only once the retries are spent does the tile count as failed.
  // An audio asset without artwork does not retry: it has no picture to wait for.
  const maxRetries = audioAsset ? 0 : MAX_RETRIES;
  const [retryCount, setRetryCount] = useState(0);
  const retryTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const effectiveSrc = resolvedThumbnailUrl
    ? retryCount > 0
      ? `${resolvedThumbnailUrl}&_r=${retryCount}`
      : resolvedThumbnailUrl
    : undefined;
  const [imageState, setImageState] = useState({ url: "", loaded: false, failed: false });
  const imageStateMatches = imageState.url === (effectiveSrc ?? "");
  const imageLoaded = imageStateMatches && imageState.loaded;
  const imageFailed = imageStateMatches && imageState.failed && retryCount >= maxRetries;

  useEffect(() => {
    return () => {
      if (retryTimerRef.current !== null) clearTimeout(retryTimerRef.current);
    };
  }, [resolvedThumbnailUrl]);

  // A tab that comes back to the foreground may have stalled image requests.
  const handleVisibilityChange = useCallback(() => {
    if (document.visibilityState === "visible" && imageState.failed && !audioAsset) {
      if (retryTimerRef.current !== null) {
        clearTimeout(retryTimerRef.current);
        retryTimerRef.current = null;
      }
      setRetryCount((n) => n + 1);
      setImageState({ url: "", loaded: false, failed: false });
    }
  }, [audioAsset, imageState.failed]);

  useEffect(() => {
    document.addEventListener("visibilitychange", handleVisibilityChange);
    return () => document.removeEventListener("visibilitychange", handleVisibilityChange);
  }, [handleVisibilityChange]);

  const handleImageError = useCallback(() => {
    if (!effectiveSrc) return;
    setImageState({ url: effectiveSrc, loaded: false, failed: true });
    if (retryCount < maxRetries) {
      const delay = Math.pow(2, retryCount) * 1000;
      retryTimerRef.current = setTimeout(() => {
        retryTimerRef.current = null;
        setRetryCount((n) => n + 1);
        setImageState({ url: "", loaded: false, failed: false });
      }, delay);
    }
  }, [effectiveSrc, maxRetries, retryCount]);

  const title =
    asset.original_filename?.replace(/\.[^/.]+$/, "") ||
    t("assets.mediaThumbnail.audio_file_fallback");
  const showTextTile = audioAsset && !imageLoaded;
  const showWarning = !audioAsset && Boolean(resolvedThumbnailUrl) && imageFailed;

  return (
    <div
      className={cx("relative h-full w-full cursor-pointer outline-none", className)}
      onClick={onClick}
      role="button"
      tabIndex={0}
      aria-label={getAssetAriaLabel(asset)}
      aria-pressed={isSelectionMode ? isSelected : undefined}
      onKeyDown={(e) => {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          onClick?.(e as unknown as React.MouseEvent);
        }
      }}
    >
      <div
        className={cx(
          "absolute inset-0 overflow-hidden bg-bg-sunken",
          "transition-transform duration-fast ease-enter",
          isSelected && "scale-95 ring-2 ring-accent",
        )}
        style={placeholder ? { background: placeholder } : undefined}
      >
        {showTextTile ? (
          <div className="flex h-full w-full flex-col justify-between p-3 text-left">
            <span className="line-clamp-3 text-body font-medium text-fg">{title}</span>
            {duration ? (
              <span className="text-caption text-fg-muted tabular-nums">{duration}</span>
            ) : null}
          </div>
        ) : null}
        {showWarning ? (
          <div className="flex h-full w-full items-center justify-center text-warning">
            <TriangleAlert className="size-5" aria-hidden="true" />
            <span className="sr-only">{t("assets.mediaThumbnail.no_preview")}</span>
          </div>
        ) : null}
        {effectiveSrc && !imageFailed ? (
          <img
            src={effectiveSrc}
            alt={asset.original_filename || t("assets.mediaThumbnail.asset_alt_text")}
            className={cx(
              "h-full w-full object-cover transition-opacity duration-slow ease-enter",
              imageLoaded ? "opacity-100" : "opacity-0",
            )}
            loading="lazy"
            onLoad={() => setImageState({ url: effectiveSrc, loaded: true, failed: false })}
            onError={handleImageError}
          />
        ) : null}
        {videoAsset && duration ? (
          <span className="absolute right-1.5 bottom-1.5 rounded-sm bg-scrim px-1.5 text-caption text-on-media tabular-nums">
            {duration}
          </span>
        ) : null}
        {videoAsset ? (
          <span className="sr-only">{t("assets.mediaThumbnail.video_sr_only")}</span>
        ) : null}
        {audioAsset ? (
          <span className="sr-only">{t("assets.mediaThumbnail.audio_sr_only")}</span>
        ) : null}
        {!isSelectionMode ? (
          <MediaCompositionBadges composition={composition} offsetTop={false} />
        ) : null}
      </div>
      {isSelected ? (
        <span className="pointer-events-none absolute top-2 left-2 flex size-5 items-center justify-center rounded-full bg-scrim text-on-media">
          <Check className="size-3" aria-hidden="true" />
        </span>
      ) : null}
    </div>
  );
};

export default MediaThumbnail;
