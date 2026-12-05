import { Badge } from "@lumilio/ui";
import { DefinitionList, SpecStrip } from "@/components/ledger";
import { useI18n } from "@/lib/i18n.tsx";
import { formatCaptureStamp } from "../formatCapture";
import { formatBytes } from "@/lib/utils/formatters";
import type { Asset, VideoSpecificMetadata } from "@/lib/http-commons";
import { isVideoMetadata } from "@/lib/http-commons";
import { readAssetPlacement } from "./assetRepository";
import {
  AssetInfoHeader,
  DescriptionField,
  InfoSection,
  MeasureBox,
  cameraName,
  formatDuration,
  formatFromMime,
} from "./InfoParts";
import { Rating } from "./Rating";
import TagList from "./TagList";
import { useAssetEdits } from "./useAssetEdits";

interface VideoInfoViewProps {
  asset: Asset;
  onAssetUpdate?: (updatedAsset: Asset) => void;
}

/** A video's facts: its measurements as spec strips, the rest as definition lists. */
export default function VideoInfoView({ asset, onAssetUpdate }: VideoInfoViewProps) {
  const { t, i18n } = useI18n();
  const edits = useAssetEdits(asset, onAssetUpdate);
  const metadata = isVideoMetadata(asset.type, asset.specific_metadata)
    ? ((asset.specific_metadata ?? {}) as VideoSpecificMetadata)
    : ({} as VideoSpecificMetadata);
  const placement = readAssetPlacement(asset);
  const recorded = asset.taken_time || asset.upload_time;
  const recordedDisplay = recorded
    ? formatCaptureStamp(recorded, asset.capture_offset_minutes, i18n.resolvedLanguage, "medium")
    : "";
  const { width, height } = asset;
  const format = formatFromMime(asset.mime_type);
  const hasGPS = typeof asset.gps_latitude === "number" && typeof asset.gps_longitude === "number";

  return (
    <>
      <AssetInfoHeader asset={asset} time={recordedDisplay} />

      <div className="flex flex-wrap gap-1.5">
        <Badge>{t("assets.videoInfoView.video_badge")}</Badge>
        {format && <Badge>{format}</Badge>}
      </div>

      <MeasureBox>
        <SpecStrip
          items={[
            {
              label: t("assets.info.dimensions", "Dimensions"),
              value: width && height ? `${width} × ${height}` : null,
            },
            { label: t("assets.info.duration", "Duration"), value: formatDuration(asset.duration) },
            {
              label: t("assets.info.size", "Size"),
              value: asset.file_size ? formatBytes(asset.file_size, 1) : null,
            },
          ]}
        />
        <SpecStrip
          items={[
            { label: t("assets.info.codec", "Codec"), value: metadata.codec },
            {
              label: t("assets.info.bitrate", "Bitrate"),
              value: metadata.bitrate ? `${(metadata.bitrate / 1_000_000).toFixed(1)} Mbps` : null,
            },
            {
              label: t("assets.info.frameRate", "Frame rate"),
              value: metadata.frame_rate ? `${metadata.frame_rate.toFixed(0)} fps` : null,
            },
          ]}
        />
      </MeasureBox>

      <DefinitionList
        items={[
          {
            label: t("assets.info.camera", "Camera"),
            value: cameraName(metadata.camera_make, metadata.camera_model),
          },
          ...(hasGPS
            ? [
                {
                  label: t("assets.videoInfoView.recording_location"),
                  value: (
                    <span className="font-mono text-mono">
                      {asset.gps_latitude!.toFixed(4)}, {asset.gps_longitude!.toFixed(4)}
                    </span>
                  ),
                },
              ]
            : []),
          { label: t("assets.info.repository", "Repository"), value: placement.repository },
          {
            label: t("assets.info.path", "Path"),
            value: placement.path ? (
              <span className="font-mono text-mono break-all">{placement.path}</span>
            ) : null,
          },
        ]}
      />

      <InfoSection label={t("assets.info.rating", "Rating")}>
        <Rating
          rating={edits.rating}
          onRatingChange={edits.changeRating}
          disabled={edits.isPending}
        />
      </InfoSection>

      <InfoSection label={t("assets.basicInfo.description")}>
        <DescriptionField
          value={edits.description}
          onCommit={edits.changeDescription}
          disabled={edits.isPending}
        />
      </InfoSection>

      <TagList assetId={asset.asset_id} />
    </>
  );
}
