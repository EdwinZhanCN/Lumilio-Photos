import { useEffect, useMemo, useRef, type ReactNode } from "react";
import { ChevronLeft, ChevronRight, Download, X } from "lucide-react";
import { IconButton, OverlayLayer } from "@lumilio/ui";
import { WorkbenchPage } from "@/components/page";
import { useI18n } from "@/lib/i18n.tsx";
import { shareUrls } from "../../model/shareUrls";
import type { components } from "@/lib/http-commons/schema.d.ts";

type PublicAssetDTO = components["schemas"]["dto.PublicAssetDTO"];

export interface PublicShareLightboxProps {
  token: string;
  assets: PublicAssetDTO[];
  activeAssetId: string;
  onNavigate: (assetId: string) => void;
  onClose: () => void;
  allowDownload: boolean;
  includeOriginals: boolean;
}

/**
 * The public viewer: a black Workbench with one top bar (close, and download
 * when the owner allows originals) and previous/next at the edges. It is not
 * the authenticated AssetViewer, which carries like, delete, album, and export
 * actions that make no sense on a tokenless page.
 */
export function PublicShareLightbox({
  token,
  assets,
  activeAssetId,
  onNavigate,
  onClose,
  allowDownload,
  includeOriginals,
}: PublicShareLightboxProps): ReactNode {
  const { t } = useI18n();
  const closeRef = useRef<HTMLButtonElement>(null);
  const index = assets.findIndex((a) => a.asset_id === activeAssetId);
  const asset = index >= 0 ? assets[index] : undefined;
  const prevId = index > 0 ? assets[index - 1]?.asset_id : undefined;
  const nextId = index >= 0 && index < assets.length - 1 ? assets[index + 1]?.asset_id : undefined;

  useEffect(() => {
    closeRef.current?.focus();
  }, []);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
      else if (e.key === "ArrowLeft" && prevId) onNavigate(prevId);
      else if (e.key === "ArrowRight" && nextId) onNavigate(nextId);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [nextId, onClose, onNavigate, prevId]);

  const canDownloadOriginal = allowDownload && includeOriginals;
  const downloadUrl = useMemo(
    () => (asset?.asset_id ? shareUrls.getOriginalUrl(token, asset.asset_id) : undefined),
    [asset?.asset_id, token],
  );

  if (!asset || !asset.asset_id) return null;

  const edge =
    "absolute top-1/2 -translate-y-1/2 transition-opacity duration-fast max-sm:opacity-100 " +
    "opacity-0 has-[:focus-visible]:opacity-100 group-hover/stage:opacity-100";

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={t("share.public.lightbox.label", "Viewer")}
      className="fixed inset-0 z-lightbox"
    >
      <OverlayLayer level="lightbox">
        <WorkbenchPage
          surround="black"
          className="h-full"
          bar={
            <div className="flex h-12 items-center justify-between px-2">
              <IconButton
                ref={closeRef}
                onMedia
                label={t("common.close", "Close")}
                icon={<X />}
                onClick={onClose}
              />
              {canDownloadOriginal && downloadUrl ? (
                <IconButton
                  onMedia
                  label={t("share.public.lightbox.download", "Download")}
                  icon={<Download />}
                  render={<a href={downloadUrl} download />}
                />
              ) : null}
            </div>
          }
        >
          <div className="group/stage relative flex h-full w-full items-center justify-center p-2">
            {asset.type === "VIDEO" ? (
              <video
                key={asset.asset_id}
                src={shareUrls.getWebVideoUrl(token, asset.asset_id)}
                controls
                autoPlay
                className="max-h-full max-w-full"
              />
            ) : asset.type === "AUDIO" ? (
              <audio
                key={asset.asset_id}
                src={shareUrls.getWebAudioUrl(token, asset.asset_id)}
                controls
                autoPlay
                className="w-full max-w-md"
              />
            ) : (
              <img
                key={asset.asset_id}
                src={shareUrls.getThumbnailUrl(token, asset.asset_id, "large")}
                alt=""
                className="max-h-full max-w-full object-contain"
              />
            )}
            {prevId ? (
              <div className={`${edge} left-2`}>
                <IconButton
                  onMedia
                  size="lg"
                  label={t("common.previous", "Previous")}
                  icon={<ChevronLeft />}
                  onClick={() => onNavigate(prevId)}
                />
              </div>
            ) : null}
            {nextId ? (
              <div className={`${edge} right-2`}>
                <IconButton
                  onMedia
                  size="lg"
                  label={t("common.next", "Next")}
                  icon={<ChevronRight />}
                  onClick={() => onNavigate(nextId)}
                />
              </div>
            ) : null}
          </div>
        </WorkbenchPage>
      </OverlayLayer>
    </div>
  );
}

export default PublicShareLightbox;
