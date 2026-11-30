import { useState } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import { Badge, Dialog } from "@lumilio/ui";
import { DefinitionList } from "@/components/ledger";
import { useMessage } from "@/features/notifications";
import { useI18n } from "@/lib/i18n.tsx";
import { $api } from "@/lib/http-commons/queryClient";
import type { components } from "@/lib/http-commons/schema.d.ts";
import { ExifDataDisplay, countExifFields, downloadExifJson } from "./ExifDataDisplay";
import type { Asset } from "@/lib/http-commons";
import { isPhotoMetadata, isVideoMetadata, isAudioMetadata } from "@/lib/http-commons";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import PhotoInfoView from "./PhotoInfoView";
import VideoInfoView from "./VideoInfoView";
import AudioInfoView from "./AudioInfoView";
import { AssetInfoHeader } from "./InfoParts";
import { useAssetOCR } from "../../../api/useAssetOCR";

type Schemas = components["schemas"];
type AssetExifResponse = Schemas["dto.AssetExifResponseDTO"];

interface FullScreenBasicInfoProps {
  asset?: Asset;
  onAssetUpdate?: (updatedAsset: Asset) => void;
}

/**
 * The content of the viewer's info panel for the active asset: the kind's
 * view, plus the raw EXIF dialog for photographs. The panel chrome is the
 * caller's (a `SidePanel` or a `Drawer`).
 */
export default function FullScreenBasicInfo({ asset, onAssetUpdate }: FullScreenBasicInfoProps) {
  const showMessage = useMessage();
  const { t } = useI18n();
  const [exifOpen, setExifOpen] = useState(false);

  const exifQuery = $api.useQuery(
    "get",
    "/api/v1/assets/{id}/exif",
    {
      params: { path: { id: asset?.asset_id ?? "" } },
    },
    {
      enabled: false,
      retry: 1,
    },
  ) as UseQueryResult<AssetExifResponse, unknown>;
  const ocrQuery = useAssetOCR(asset?.asset_id, asset?.type === "PHOTO");

  const rawExif = (exifQuery.data?.exif_raw as Record<string, unknown> | undefined) ?? null;
  const rawExifForDisplay =
    rawExif && Object.keys(rawExif).length > 0 ? (rawExif as Record<string, any>) : null;

  const handleViewExif = async () => {
    if (!asset?.asset_id) {
      showMessage("error", t("assets.basicInfo.errors.noAssetId"));
      return;
    }

    setExifOpen(true);

    const result = await exifQuery.refetch();

    if (result.isError) {
      const message = localizeAPIProblem(
        result.error,
        t,
        t("assets.basicInfo.errors.extractFailed", { message: t("home.errors.unknown") }),
      );
      showMessage("error", message);
      return;
    }

    const payload = result.data;
    const exifRaw = payload?.exif_raw as Record<string, unknown> | undefined;
    if (!exifRaw || Object.keys(exifRaw).length === 0) {
      showMessage("info", t("assets.basicInfo.exifNotAvailable"));
    }
  };

  const isLoadingExif = exifQuery.isFetching && !rawExifForDisplay;

  if (!asset) {
    return null;
  }

  const assetType = asset.type;
  const metadata = asset.specific_metadata;

  if (isPhotoMetadata(assetType, metadata)) {
    return (
      <>
        <PhotoInfoView
          asset={asset}
          onAssetUpdate={onAssetUpdate}
          onExtractExif={handleViewExif}
          isLoadingExif={isLoadingExif}
          ocrResult={ocrQuery.data?.ocr_result}
          isLoadingOCR={ocrQuery.isLoading}
          ocrError={ocrQuery.error}
          onRetryOCR={() => void ocrQuery.refetch()}
        />
        <Dialog
          open={exifOpen}
          onOpenChange={setExifOpen}
          size="lg"
          title={t("studio.exif.title")}
          description={
            rawExifForDisplay
              ? t("studio.exif.fieldsCount", { count: countExifFields(rawExifForDisplay) })
              : undefined
          }
          cancelLabel={t("common.close")}
          secondaryAction={{
            label: t("studio.exif.download"),
            onClick: () => downloadExifJson(rawExifForDisplay),
            disabled: isLoadingExif || !rawExifForDisplay,
          }}
        >
          <ExifDataDisplay exifData={rawExifForDisplay} isLoading={isLoadingExif} />
        </Dialog>
      </>
    );
  }

  if (isVideoMetadata(assetType, metadata)) {
    return <VideoInfoView asset={asset} onAssetUpdate={onAssetUpdate} />;
  }

  if (isAudioMetadata(assetType, metadata)) {
    return <AudioInfoView asset={asset} onAssetUpdate={onAssetUpdate} />;
  }

  // Generic view for unknown types.
  return (
    <>
      <AssetInfoHeader asset={asset} time="" />
      <Badge>{t("assets.fullScreenBasicInfo.unknown_asset_type")}</Badge>
      <DefinitionList
        items={[
          {
            label: t("assets.info.type", "Type"),
            value: asset.mime_type || t("assets.fullScreenBasicInfo.unknown_type"),
          },
          {
            label: t("assets.info.size", "Size"),
            value: asset.file_size ? `${(asset.file_size / 1024 / 1024).toFixed(1)} MB` : null,
          },
        ]}
      />
    </>
  );
}
