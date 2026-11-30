import { Badge } from "@lumilio/ui";
import { DefinitionList, SpecStrip } from "@/components/ledger";
import { useI18n } from "@/lib/i18n.tsx";
import { formatCaptureStamp } from "../formatCapture";
import { formatBytes } from "@/lib/utils/formatters";
import type { Asset, AudioSpecificMetadata } from "@/lib/http-commons";
import { isAudioMetadata } from "@/lib/http-commons";
import { readAssetPlacement } from "./assetRepository";
import {
  AssetInfoHeader,
  DescriptionField,
  InfoSection,
  MeasureBox,
  formatDuration,
  formatFromMime,
} from "./InfoParts";
import { Rating } from "./Rating";
import TagList from "./TagList";
import { useAssetEdits } from "./useAssetEdits";

interface AudioInfoViewProps {
  asset: Asset;
  onAssetUpdate?: (updatedAsset: Asset) => void;
}

/** A track's facts: its measurements as spec strips, its credits as a definition list. */
export default function AudioInfoView({ asset, onAssetUpdate }: AudioInfoViewProps) {
  const { t, i18n } = useI18n();
  const edits = useAssetEdits(asset, onAssetUpdate);
  const metadata = isAudioMetadata(asset.type, asset.specific_metadata)
    ? ((asset.specific_metadata ?? {}) as AudioSpecificMetadata)
    : ({} as AudioSpecificMetadata);
  const placement = readAssetPlacement(asset);
  const uploadDisplay = asset.upload_time
    ? formatCaptureStamp(asset.upload_time, null, i18n.resolvedLanguage, "medium")
    : "";
  const format = formatFromMime(asset.mime_type);
  const channels = metadata.channels
    ? metadata.channels === 1
      ? t("assets.audioInfoView.channels_mono")
      : metadata.channels === 2
        ? t("assets.audioInfoView.channels_stereo")
        : t("assets.audioInfoView.channels_count", { count: metadata.channels })
    : null;

  return (
    <>
      <AssetInfoHeader asset={asset} time={uploadDisplay} />

      <div className="flex flex-wrap gap-1.5">
        <Badge>{t("assets.audioInfoView.audio_badge")}</Badge>
        {format && <Badge>{format}</Badge>}
      </div>

      <MeasureBox>
        <SpecStrip
          items={[
            { label: t("assets.info.duration", "Duration"), value: formatDuration(asset.duration) },
            {
              label: t("assets.info.size", "Size"),
              value: asset.file_size ? formatBytes(asset.file_size, 1) : null,
            },
            { label: t("assets.info.codec", "Codec"), value: metadata.codec },
          ]}
        />
        <SpecStrip
          items={[
            {
              label: t("assets.info.bitrate", "Bitrate"),
              value: metadata.bitrate ? `${(metadata.bitrate / 1000).toFixed(0)} kbps` : null,
            },
            {
              label: t("assets.info.sampleRate", "Sample rate"),
              value: metadata.sample_rate
                ? `${(metadata.sample_rate / 1000).toFixed(1)} kHz`
                : null,
            },
            { label: t("assets.info.channels", "Channels"), value: channels },
          ]}
        />
      </MeasureBox>

      <DefinitionList
        items={[
          { label: t("assets.info.trackTitle", "Title"), value: metadata.title },
          { label: t("assets.info.artist", "Artist"), value: metadata.artist },
          { label: t("assets.info.album", "Album"), value: metadata.album },
          { label: t("assets.info.genre", "Genre"), value: metadata.genre },
          { label: t("assets.info.year", "Year"), value: metadata.year },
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
