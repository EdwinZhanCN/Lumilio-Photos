import { Button, Badge, Spinner } from "@lumilio/ui";
import { DefinitionList, SpecStrip } from "@/components/ledger";
import { useI18n } from "@/lib/i18n.tsx";
import { useAssetLocationCluster } from "../../../api/useAssetLocationCluster";
import { MapComponent } from "../../../map";
import { assetToPhotoLocation } from "../../../map/assetLocation";
import { formatCaptureStamp } from "../formatCapture";
import { formatBytes } from "@/lib/utils/formatters";
import type { Asset, PhotoSpecificMetadata } from "@/lib/http-commons";
import { isPhotoMetadata } from "@/lib/http-commons";
import type { components } from "@/lib/http-commons/schema.d.ts";
import { OCRTextSection } from "./OCRTextSection";
import { readAssetPlacement } from "./assetRepository";
import {
  AssetInfoHeader,
  DescriptionField,
  InfoSection,
  MeasureBox,
  cameraName,
  formatFromMime,
} from "./InfoParts";
import { Rating } from "./Rating";
import TagList from "./TagList";
import { useAssetEdits } from "./useAssetEdits";

type OCRResult = components["schemas"]["dto.AssetOCRResultDTO"];

interface PhotoInfoViewProps {
  asset: Asset;
  onAssetUpdate?: (updatedAsset: Asset) => void;
  onExtractExif: () => void;
  isLoadingExif: boolean;
  ocrResult?: OCRResult;
  isLoadingOCR: boolean;
  ocrError: unknown;
  onRetryOCR: () => void;
}

const present = (value: unknown): value is string | number =>
  value !== undefined && value !== null && value !== "";

/** A photograph's facts: the capture as a spec strip, the rest as definition lists. */
export default function PhotoInfoView({
  asset,
  onAssetUpdate,
  onExtractExif,
  isLoadingExif,
  ocrResult,
  isLoadingOCR,
  ocrError,
  onRetryOCR,
}: PhotoInfoViewProps) {
  const { t, i18n } = useI18n();
  const edits = useAssetEdits(asset, onAssetUpdate);
  const metadata = isPhotoMetadata(asset.type, asset.specific_metadata)
    ? ((asset.specific_metadata ?? {}) as PhotoSpecificMetadata)
    : ({} as PhotoSpecificMetadata);
  const hasGPS = typeof asset.gps_latitude === "number" && typeof asset.gps_longitude === "number";
  const locationClusterQuery = useAssetLocationCluster({
    latitude: hasGPS ? asset.gps_latitude : undefined,
    longitude: hasGPS ? asset.gps_longitude : undefined,
  });
  const cluster = locationClusterQuery.cluster;
  const locationName =
    cluster?.label || [cluster?.city, cluster?.region, cluster?.country].filter(Boolean).join(", ");
  const placement = readAssetPlacement(asset);

  const takenTime = asset.taken_time || asset.upload_time;
  const takenDisplay = takenTime
    ? formatCaptureStamp(takenTime, asset.capture_offset_minutes, i18n.resolvedLanguage, "medium")
    : "";
  const { width, height } = asset;
  const format = formatFromMime(asset.mime_type);
  const photoLocation = hasGPS ? assetToPhotoLocation(asset) : null;

  return (
    <>
      <AssetInfoHeader asset={asset} time={takenDisplay} />

      {(metadata.is_raw || format) && (
        <div className="flex flex-wrap gap-1.5">
          {metadata.is_raw && <Badge>{t("assets.photoInfoView.raw_badge")}</Badge>}
          {format && <Badge>{format}</Badge>}
        </div>
      )}

      <MeasureBox>
        <SpecStrip
          items={[
            {
              label: t("assets.info.resolution", "Resolution"),
              value: width && height ? `${((width * height) / 1_000_000).toFixed(1)} MP` : null,
            },
            {
              label: t("assets.info.dimensions", "Dimensions"),
              value: width && height ? `${width} × ${height}` : null,
            },
            {
              label: t("assets.info.size", "Size"),
              value: asset.file_size ? formatBytes(asset.file_size, 1) : null,
            },
          ]}
        />
        <SpecStrip
          items={[
            {
              label: t("assets.info.iso", "ISO"),
              value: present(metadata.iso_speed) ? metadata.iso_speed : null,
            },
            {
              label: t("assets.info.focalLength", "Focal"),
              value: present(metadata.focal_length) ? `${metadata.focal_length} mm` : null,
            },
            {
              label: t("assets.info.aperture", "Aperture"),
              value: present(metadata.f_number) ? `ƒ${metadata.f_number}` : null,
            },
            {
              label: t("assets.info.shutter", "Shutter"),
              value: present(metadata.exposure_time)
                ? `${metadata.exposure_time} ${t("assets.photoInfoView.exposure_suffix")}`
                : null,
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
          { label: t("assets.info.lens", "Lens"), value: metadata.lens_model },
          {
            label: t("assets.info.exposureBias", "Exposure bias"),
            value: present(metadata.exposure_compensation)
              ? `${metadata.exposure_compensation} ${t("assets.photoInfoView.ev_suffix")}`
              : null,
          },
          { label: t("assets.info.repository", "Repository"), value: placement.repository },
          {
            label: t("assets.info.path", "Path"),
            value: placement.path ? (
              <span className="font-mono text-mono break-all">{placement.path}</span>
            ) : null,
          },
        ]}
      />

      {hasGPS && (
        <InfoSection label={t("assets.basicInfo.location")}>
          <DefinitionList
            items={[
              {
                label: t("assets.info.place", "Place"),
                value: locationClusterQuery.isLoading ? (
                  <span className="inline-flex items-center gap-2 text-fg-muted">
                    <Spinner size={12} label={null} />
                    {t("assets.basicInfo.loadingLocation")}
                  </span>
                ) : (
                  locationName || null
                ),
              },
              {
                label: t("assets.basicInfo.latitude"),
                value: (
                  <span className="font-mono text-mono">{asset.gps_latitude!.toFixed(6)}</span>
                ),
              },
              {
                label: t("assets.basicInfo.longitude"),
                value: (
                  <span className="font-mono text-mono">{asset.gps_longitude!.toFixed(6)}</span>
                ),
              },
            ]}
          />
          {photoLocation && (
            <div className="h-48 overflow-hidden rounded-lg border border-border">
              <MapComponent
                photoLocations={[photoLocation]}
                showSinglePhoto={true}
                height="100%"
                zoom={15}
              />
            </div>
          )}
        </InfoSection>
      )}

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

      <OCRTextSection
        result={ocrResult}
        isLoading={isLoadingOCR}
        error={ocrError}
        onRetry={onRetryOCR}
      />

      <Button fullWidth pending={isLoadingExif} disabled={edits.isPending} onClick={onExtractExif}>
        {isLoadingExif ? t("assets.basicInfo.extracting") : t("assets.basicInfo.viewExif")}
      </Button>
    </>
  );
}
