import { useEffect, useMemo, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { X } from "lucide-react";
import { IconButton, Spinner } from "@lumilio/ui";
import type { Asset } from "@/lib/assets/types";
import { useI18n } from "@/lib/i18n";
import { useStackCarouselAssets } from "../../../../api/useStackCarouselAssets";
import AssetViewer from "../../../viewer/AssetViewer";

interface StackCarouselOverlayProps {
  asset: Asset;
  focusAssetId?: string;
  open: boolean;
  onClose: () => void;
}

const overlayMessageClasses =
  "fixed inset-0 z-lightbox isolate flex items-center justify-center bg-media-black";

export default function StackCarouselOverlay({
  asset,
  focusAssetId,
  open,
  onClose,
}: StackCarouselOverlayProps) {
  const { t } = useI18n();
  const { assets, isLoading, error } = useStackCarouselAssets(asset, open);
  const [activeAssetId, setActiveAssetId] = useState<string | undefined>(
    focusAssetId ?? asset.asset_id,
  );

  useEffect(() => {
    if (!open) return;
    setActiveAssetId(focusAssetId ?? asset.asset_id);
  }, [asset.asset_id, focusAssetId, open]);

  const slideIndex = useMemo(() => {
    if (!activeAssetId) return -1;
    return assets.findIndex((item) => item.asset_id === activeAssetId);
  }, [activeAssetId, assets]);

  if (!open) {
    return null;
  }

  const renderOverlay = (content: ReactNode) => {
    if (typeof document === "undefined") return content;
    return createPortal(content, document.body);
  };

  if (isLoading) {
    return renderOverlay(
      <div className={overlayMessageClasses}>
        <IconButton
          label={t("assets.stackDetail.close", { defaultValue: "Close stack details" })}
          icon={<X />}
          onMedia
          className="absolute top-2 left-4"
          onClick={onClose}
        />
        <p className="flex items-center gap-2 text-body text-on-media">
          <Spinner label={null} />
          {t("assets.stackCarousel.loading", { defaultValue: "Loading stack assets..." })}
        </p>
      </div>,
    );
  }

  if (error || assets.length === 0) {
    return renderOverlay(
      <div className={overlayMessageClasses}>
        <IconButton
          label={t("assets.stackDetail.close", { defaultValue: "Close stack details" })}
          icon={<X />}
          onMedia
          className="absolute top-2 left-4"
          onClick={onClose}
        />
        <div className="mx-4 flex max-w-md flex-col items-start gap-2 text-on-media">
          <p className="text-title">
            {t("assets.stackCarousel.error", {
              defaultValue: "Stack assets are temporarily unavailable.",
            })}
          </p>
          <p className="text-body text-on-media-muted">
            {t("assets.stackCarousel.errorHint", { defaultValue: "Try again in a moment." })}
          </p>
        </div>
      </div>,
    );
  }

  return renderOverlay(
    <AssetViewer
      photos={assets}
      initialSlide={slideIndex >= 0 ? slideIndex : 0}
      slideIndex={slideIndex >= 0 ? slideIndex : undefined}
      onClose={onClose}
      onNavigate={setActiveAssetId}
      stack
    />,
  );
}
