import { ImageOff } from "lucide-react";
import { SegmentedControl, IconButton, Spinner } from "@lumilio/ui";
import { $api } from "@/lib/http-commons/queryClient";
import { AssetAvailabilityNotice } from "../AssetAvailabilityNotice";
import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { MediaPlayer, MediaProvider, type MediaPlayerInstance } from "@vidstack/react";
import { useSearchParams } from "react-router-dom";

import { assetUrls } from "@/lib/assets/assetUrls";
import { announceMediaPlayback } from "@/lib/media/mediaCoordinator";
import { isAudio, isVideo } from "../../../model/mediaTypes";
import { Asset } from "@/lib/assets/types";
import "@vidstack/react/player/styles/base.css";
import "@vidstack/react/player/styles/default/theme.css";
import "@vidstack/react/player/styles/default/layouts/video.css";
import "@vidstack/react/player/styles/default/layouts/audio.css";
import "./player.css";

import {
  defaultLayoutIcons,
  DefaultAudioLayout,
  DefaultVideoLayout,
} from "@vidstack/react/player/layouts/default";
import { useI18n } from "@/lib/i18n";
import { useAssetMediaItem } from "../../../api/useAssetMediaItem";
import { useLivePhotoPlayback } from "../useLivePhotoPlayback";
import { LivePhotos } from "./LivePhotos";

interface MediaViewerProps {
  asset: Asset;
  className?: string;
  /** Whether this slide is the currently active one in the carousel. */
  isActive?: boolean;
  selectedAssetId?: string;
  onSelectedAssetChange?: (assetId: string) => void;
  /** Optional start time in milliseconds (e.g. semantic search best frame). */
  startTimeMs?: number;
  /** Receives the still image element, so the viewer can move it to and from its tile. */
  imageRef?: (image: HTMLImageElement | null) => void;
  /** Called when the still image has loaded, with the element at its final place. */
  onImageLoad?: (image: HTMLImageElement) => void;
}

/**
 * MediaViewer renders the appropriate viewer for an asset.
 *
 * For Live Photo media items the still image is shown by default. A Live Photo
 * icon button appears in the top-left corner; hovering (or pressing on touch
 * devices) plays the motion video as a translucent layer over the still image,
 * replicating the native Apple Live Photo experience without any visible
 * player controls.
 */
const MediaViewer: React.FC<MediaViewerProps> = ({
  asset,
  className = "",
  isActive = true,
  selectedAssetId: controlledSelectedAssetId,
  onSelectedAssetChange,
  startTimeMs: startTimeMsProp,
  imageRef,
  onImageLoad,
}) => {
  const { t } = useI18n();
  const [searchParams] = useSearchParams();
  const startTimeMs = useMemo(() => {
    if (startTimeMsProp != null && Number.isFinite(startTimeMsProp)) {
      return startTimeMsProp;
    }
    const raw = searchParams.get("t_ms");
    if (!raw) return undefined;
    const parsed = Number(raw);
    return Number.isFinite(parsed) && parsed > 0 ? parsed : undefined;
  }, [searchParams, startTimeMsProp]);
  const videoStartTimeSeconds =
    startTimeMs != null && Number.isFinite(startTimeMs) && startTimeMs > 0
      ? startTimeMs / 1000
      : undefined;
  const videoPlayerRef = useRef<MediaPlayerInstance>(null);
  const seekToSemanticMatch = useCallback(() => {
    if (videoStartTimeSeconds == null || videoPlayerRef.current == null) return;
    videoPlayerRef.current.currentTime = videoStartTimeSeconds;
  }, [videoStartTimeSeconds]);
  const videoAsset = isVideo(asset);
  const audioAsset = isAudio(asset);
  const mediaItemQuery = useAssetMediaItem(asset.asset_id, isActive);
  const mediaItem = mediaItemQuery.data?.media_item;
  const components = useMemo(() => mediaItem?.components ?? [], [mediaItem?.components]);
  const isLivePhoto = mediaItem?.media_kind === "live_photo";
  const motionComponent = components.find((component) => component.relation === "live_photo_video");
  const livePhotoVideoUrl = motionComponent?.asset_id
    ? assetUrls.getWebVideoUrl(motionComponent.asset_id)
    : undefined;
  const visualComponents = components.filter(
    (component) => component.relation === "raw_original" || component.relation === "jpeg_original",
  );
  const [internalSelectedAssetId, setInternalSelectedAssetId] = useState(asset.asset_id);
  const selectedAssetId = controlledSelectedAssetId ?? internalSelectedAssetId;

  useEffect(() => {
    if (controlledSelectedAssetId !== undefined) return;
    setInternalSelectedAssetId(mediaItem?.primary_asset_id ?? asset.asset_id);
  }, [asset.asset_id, controlledSelectedAssetId, mediaItem?.primary_asset_id]);

  const selectAsset = (assetId?: string) => {
    if (!assetId) return;
    if (controlledSelectedAssetId === undefined) {
      setInternalSelectedAssetId(assetId);
    }
    onSelectedAssetChange?.(assetId);
  };

  const setImage = useCallback(
    (image: HTMLImageElement | null) => {
      imageRef?.(image);
      if (image?.complete && image.naturalWidth > 0) onImageLoad?.(image);
    },
    [imageRef, onImageLoad],
  );

  const { videoRef, isPlaying, handlePlay, handleStop, handleEnded } = useLivePhotoPlayback();
  const playLivePhoto = () => {
    announceMediaPlayback("live-photo", true);
    handlePlay();
  };
  const stopLivePhoto = () => {
    announceMediaPlayback("live-photo", false);
    handleStop();
  };

  // Get media source URL
  const webVideoUrl =
    videoAsset && asset.asset_id ? assetUrls.getWebVideoUrl(asset.asset_id) : undefined;
  const webAudioUrl =
    audioAsset && asset.asset_id ? assetUrls.getWebAudioUrl(asset.asset_id) : undefined;

  // For photos, get large thumbnail as fallback to original
  const imageUrl =
    !videoAsset && !audioAsset && selectedAssetId
      ? assetUrls.getThumbnailUrl(selectedAssetId, "large")
      : undefined;

  const availability = $api.useQuery(
    "get",
    "/api/v1/assets/{id}/availability",
    { params: { path: { id: selectedAssetId ?? asset.asset_id ?? "" } } },
    { enabled: isActive && Boolean(selectedAssetId ?? asset.asset_id), retry: false, staleTime: 0 },
  );
  if (isActive && availability.isPending)
    return (
      <div className="flex h-full w-full items-center justify-center text-on-media-muted">
        <Spinner size={24} />
      </div>
    );
  if (availability.isError)
    return (
      <AssetAvailabilityNotice
        onRetry={() => void availability.refetch()}
        error={availability.error}
        assetId={selectedAssetId ?? asset.asset_id ?? ""}
      />
    );

  // ── Regular audio player ───────────────────────────────────────────────────
  if (audioAsset && webAudioUrl) {
    return (
      <div className={`flex h-full w-full items-center justify-center p-6 ${className}`}>
        <div className="w-full max-w-2xl swiper-no-swiping">
          <MediaPlayer
            className="lm-player"
            title={
              asset.original_filename ||
              t("assets.mediaViewer.audio_title", { defaultValue: "Audio" })
            }
            src={webAudioUrl}
            load="visible"
            crossOrigin
            playsInline
            onPlay={() => announceMediaPlayback("audio", true)}
            onPause={() => announceMediaPlayback("audio", false)}
            onError={(error) => console.error("Audio player error:", error)}
          >
            <MediaProvider />
            <DefaultAudioLayout icons={defaultLayoutIcons} colorScheme="dark" />
          </MediaPlayer>
        </div>
      </div>
    );
  }

  // ── Regular video player ───────────────────────────────────────────────────
  if (videoAsset && webVideoUrl) {
    return (
      <div className={`flex h-full w-full items-center justify-center p-6 ${className}`}>
        <div className="max-h-full w-full max-w-6xl swiper-no-swiping">
          <MediaPlayer
            className="lm-player"
            ref={videoPlayerRef}
            title={asset.original_filename || t("assets.mediaViewer.video_title")}
            src={webVideoUrl}
            load="visible"
            crossOrigin
            playsInline
            currentTime={videoStartTimeSeconds}
            onCanPlay={seekToSemanticMatch}
            onPlay={() => announceMediaPlayback("video", true)}
            onPause={() => announceMediaPlayback("video", false)}
            onError={(error) => console.error("Video player error:", error)}
          >
            <MediaProvider />
            <DefaultVideoLayout icons={defaultLayoutIcons} colorScheme="dark" />
          </MediaPlayer>
        </div>
      </div>
    );
  }

  // ── Photo display (with optional Live Photo overlay) ────────────────────────
  if (imageUrl) {
    return (
      <div className={`flex h-full w-full items-center justify-center p-6 ${className}`}>
        {/*
          The picture is contained in the stage, never larger than the original.
          Its place is known before it loads, so the opening flight lands
          exactly where it will be (containedPictureBox in viewerTransition).
        */}
        <div className="relative flex h-full w-full items-center justify-center">
          <img
            ref={setImage}
            src={imageUrl}
            alt={asset.original_filename || t("assets.mediaViewer.asset_alt_text")}
            onLoad={(event) => onImageLoad?.(event.currentTarget)}
            className="block h-full w-full object-contain select-none"
            style={{
              maxWidth: asset.width ? `${asset.width}px` : undefined,
              maxHeight: asset.height ? `${asset.height}px` : undefined,
            }}
          />

          {/* Live Photo motion video: fades in while the button is held or hovered. */}
          {isLivePhoto && livePhotoVideoUrl && (
            <video
              ref={videoRef}
              src={livePhotoVideoUrl}
              muted
              playsInline
              preload={isActive ? "auto" : "metadata"}
              onEnded={handleEnded}
              className={[
                "absolute inset-0 h-full w-full object-contain",
                "pointer-events-none select-none",
                "transition-opacity duration-base ease-enter",
                isPlaying ? "opacity-100" : "opacity-0",
              ].join(" ")}
            />
          )}

          {visualComponents.length > 1 && (
            <SegmentedControl
              size="sm"
              aria-label={t("assets.mediaViewer.componentTabs", {
                defaultValue: "Media components",
              })}
              className="absolute top-2 right-2 bg-scrim"
              value={selectedAssetId}
              onValueChange={selectAsset}
              options={visualComponents.map((component) => ({
                value: component.asset_id ?? "",
                label:
                  component.relation === "raw_original"
                    ? t("assets.mediaViewer.componentRaw", { defaultValue: "RAW" })
                    : t("assets.mediaViewer.componentJpeg", { defaultValue: "JPEG" }),
              }))}
            />
          )}

          {isLivePhoto && (
            <IconButton
              onMedia
              size="sm"
              tooltip={false}
              pressed={isPlaying}
              label={t("assets.livePhoto.playButton", { defaultValue: "Play Live Photo" })}
              icon={<LivePhotos className="size-4" />}
              onPointerEnter={playLivePhoto}
              onPointerLeave={stopLivePhoto}
              onPointerDown={playLivePhoto}
              onPointerUp={stopLivePhoto}
              className="absolute top-2 left-2 bg-scrim"
            />
          )}
        </div>
      </div>
    );
  }

  // ── Fallback for unsupported or missing media ─────────────────────────────
  return (
    <div
      className={`flex h-full w-full items-center justify-center p-6 text-on-media ${className}`}
    >
      <div className="flex flex-col items-start gap-1">
        <ImageOff className="mb-2 size-5 text-on-media-muted" aria-hidden />
        <p className="text-title">{t("assets.mediaViewer.media_not_available")}</p>
        <p className="text-body text-on-media-muted">
          {asset.original_filename || t("assets.mediaViewer.unknown_file")}
        </p>
        <p className="text-caption text-on-media-muted">
          {asset.mime_type || asset.type || t("assets.mediaViewer.unknown_type")}
        </p>
      </div>
    </div>
  );
};

export default MediaViewer;
