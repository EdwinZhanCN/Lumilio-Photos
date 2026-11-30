import {
  useCallback,
  useEffect,
  useMemo,
  useOptimistic,
  useRef,
  useState,
  useTransition,
} from "react";
import { useNavigate } from "react-router-dom";
import {
  BookPlus,
  CloudDownload,
  Download,
  Ellipsis,
  Heart,
  ImageDown,
  Images,
  Info,
  Pencil,
  RefreshCw,
  Share2,
  SquareArrowOutUpRight,
  Trash2,
} from "lucide-react";
import {
  Alert,
  Button,
  Dialog,
  IconButton,
  Menu,
  MenuItem,
  MenuSeparator,
  Spinner,
} from "@lumilio/ui";
import { AgentDockButton } from "@/components/assistant/AgentDockButton";
import { Group, Row } from "@/components/ledger";
import { useMessage } from "@/features/notifications";
import { CreateShareLinkModal } from "@/features/share";
import { assetUrls } from "@/lib/assets/assetUrls";
import { useAlbumOptions } from "@/lib/albums/useAlbumOptions";
import type { Asset } from "@/lib/http-commons";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { $api } from "@/lib/http-commons/queryClient";
import { useI18n } from "@/lib/i18n";
import { downloadPhotoBlob } from "@/lib/photo-export/download";
import { AssetDeleteImpact } from "../../components/AssetDeleteImpact";
import { downloadOriginalPhoto } from "../../api/exportPhoto";
import { useAssetActions } from "../../api/useAssetActions";
import { isExportSupported } from "../../model/mediaTypes";
import { AssetExportDialog } from "../export/AssetExportDialog";
import { RetryProcessingDialog } from "../export/RetryProcessingDialog";
import { useAssetReprocess } from "../export/useAssetReprocess";
import { NARROW_QUERY, REDUCED_MOTION_QUERY, useMediaQuery } from "./useMediaQuery";

interface AssetViewerActionsProps {
  asset: Asset | null;
  deleteTarget: Asset | null;
  showInfo: boolean;
  onToggleInfo: () => void;
  onFindSimilar: () => void;
  onAssetUpdate: (asset: Asset) => void;
  onAssetDelete: (assetId: string) => void;
}

/** The viewer bar's tools, with the mutations and dialogs they launch. */
export function AssetViewerActions({
  asset,
  deleteTarget,
  showInfo,
  onToggleInfo,
  onFindSimilar,
  onAssetUpdate,
  onAssetDelete,
}: AssetViewerActionsProps) {
  const { t } = useI18n();
  const navigate = useNavigate();
  const showMessage = useMessage();
  const reducedMotion = useMediaQuery(REDUCED_MOTION_QUERY);
  const narrow = useMediaQuery(NARROW_QUERY);
  const { toggleLike, deleteAsset } = useAssetActions();
  const reprocess = useAssetReprocess(asset ?? undefined);
  const [exportAsset, setExportAsset] = useState<Asset | null>(null);
  const [shareAsset, setShareAsset] = useState<Asset | null>(null);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [deleteReady, setDeleteReady] = useState(false);
  const [isDeleting, setIsDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState<string | null>(null);
  const [albumOpen, setAlbumOpen] = useState(false);
  const [albumPendingId, setAlbumPendingId] = useState<number | null>(null);
  const [albumError, setAlbumError] = useState<string | null>(null);
  const [isDownloading, setIsDownloading] = useState(false);
  const downloadController = useRef<AbortController | null>(null);
  useEffect(() => () => downloadController.current?.abort(), []);
  const albumOptionsQuery = useAlbumOptions();
  const albums = albumOptionsQuery.data?.albums ?? [];
  const addToAlbumMutation = $api.useMutation("post", "/api/v1/albums/{id}/assets/{assetId}");
  const [, startTransition] = useTransition();
  const [optimisticLiked, setOptimisticLiked] = useOptimistic(
    asset?.liked ?? false,
    (_state, liked: boolean) => liked,
  );
  const heartRef = useRef<HTMLSpanElement>(null);

  const canExport = Boolean(asset && isExportSupported(asset));
  const originalUrl = useMemo(
    () => (asset?.asset_id ? assetUrls.getOriginalFileUrl(asset.asset_id) : ""),
    [asset?.asset_id],
  );

  const handleLikeToggle = useCallback(() => {
    if (!asset?.asset_id) return;
    const liked = !optimisticLiked;
    const assetId = asset.asset_id;
    // The heart fills and pops once; unliking only empties it.
    if (liked && !reducedMotion) {
      heartRef.current?.animate(
        [{ transform: "scale(1)" }, { transform: "scale(1.3)" }, { transform: "scale(1)" }],
        { duration: 240, easing: "cubic-bezier(0.2, 0, 0, 1)" },
      );
    }
    startTransition(async () => {
      setOptimisticLiked(liked);
      try {
        await toggleLike(assetId, liked);
        onAssetUpdate({ ...asset, liked });
      } catch (error) {
        console.error("Failed to update like status:", error);
      }
    });
  }, [
    asset,
    onAssetUpdate,
    optimisticLiked,
    reducedMotion,
    setOptimisticLiked,
    startTransition,
    toggleLike,
  ]);

  const handleDownloadOriginal = useCallback(async () => {
    if (!asset || downloadController.current) return;
    const controller = new AbortController();
    downloadController.current = controller;
    setIsDownloading(true);
    try {
      const blob = await downloadOriginalPhoto(asset, controller.signal);
      if (!controller.signal.aborted)
        downloadPhotoBlob(blob, asset.original_filename || "download");
    } catch (error) {
      if (!controller.signal.aborted)
        showMessage(
          "error",
          localizeAPIProblem(error, t, t("assets.export.downloadFailed", "Download failed.")),
        );
    } finally {
      downloadController.current = null;
      setIsDownloading(false);
    }
  }, [asset, showMessage, t]);

  const handleDelete = useCallback(async () => {
    if (!deleteTarget?.asset_id || isDeleting || !deleteReady) return;
    const assetId = deleteTarget.asset_id;
    setIsDeleting(true);
    setDeleteError(null);
    try {
      await deleteAsset(assetId);
      setDeleteOpen(false);
      onAssetDelete(assetId);
    } catch (error) {
      setDeleteError(localizeAPIProblem(error, t, t("delete.error")));
    } finally {
      setIsDeleting(false);
    }
  }, [deleteAsset, deleteTarget?.asset_id, isDeleting, deleteReady, onAssetDelete, t]);

  const handleSelectAlbum = useCallback(
    async (albumId: number) => {
      if (!asset?.asset_id) return;
      setAlbumPendingId(albumId);
      setAlbumError(null);
      try {
        await addToAlbumMutation.mutateAsync({
          params: { path: { id: albumId, assetId: asset.asset_id } },
          body: {},
        });
        setAlbumOpen(false);
      } catch (error) {
        setAlbumError(
          localizeAPIProblem(
            error,
            t,
            t("assets.viewer.addToAlbumFailed", "The asset could not be added to the album."),
          ),
        );
      } finally {
        setAlbumPendingId(null);
      }
    },
    [addToAlbumMutation, asset?.asset_id, t],
  );

  return (
    <>
      {!narrow && (
        <AgentDockButton className="inline-flex size-8 items-center justify-center rounded-md hover:bg-on-media-hover" />
      )}
      <IconButton
        onMedia
        label={t("assets.mediaViewer.toggleLike", "Toggle liked status")}
        icon={
          <span ref={heartRef} className="inline-flex">
            <Heart className={optimisticLiked ? "fill-current" : undefined} />
          </span>
        }
        pressed={optimisticLiked}
        disabled={!asset}
        onClick={handleLikeToggle}
      />
      {!narrow && (
        <>
          <IconButton
            onMedia
            label={t("exportModal.share", { defaultValue: "Share" })}
            icon={<Share2 />}
            disabled={!asset}
            onClick={() => asset && setShareAsset(asset)}
          />
          <IconButton
            onMedia
            label={t("common.edit", "Edit")}
            icon={<Pencil />}
            disabled={!asset || !canExport}
            onClick={() => asset && void navigate(`/studio?assetId=${asset.asset_id}`)}
          />
        </>
      )}
      <Menu
        align="end"
        trigger={
          <IconButton
            onMedia
            label={t("assets.viewer.download", "Download")}
            icon={<Download />}
            pending={isDownloading}
            disabled={!asset}
          />
        }
      >
        <MenuItem icon={<CloudDownload />} onSelect={() => void handleDownloadOriginal()}>
          {t("exportModal.downloadOriginal", { defaultValue: "Download Original" })}
        </MenuItem>
        {canExport && (
          <MenuItem icon={<ImageDown />} onSelect={() => asset && setExportAsset(asset)}>
            {t("photoExport.title", "Export photo")}
          </MenuItem>
        )}
      </Menu>
      <IconButton
        onMedia
        label={t("assets.mediaViewer.toggleInfo", "Toggle asset information")}
        icon={<Info />}
        pressed={showInfo}
        onClick={onToggleInfo}
      />
      <Menu
        align="end"
        trigger={
          <IconButton
            onMedia
            label={t("assets.assetsPageHeader.moreActions")}
            icon={<Ellipsis />}
            disabled={!asset}
          />
        }
      >
        {narrow && (
          <>
            <MenuItem
              icon={<Share2 />}
              disabled={!asset}
              onSelect={() => asset && setShareAsset(asset)}
            >
              {t("exportModal.share", { defaultValue: "Share" })}
            </MenuItem>
            <MenuItem
              icon={<Pencil />}
              disabled={!asset || !canExport}
              onSelect={() => asset && void navigate(`/studio?assetId=${asset.asset_id}`)}
            >
              {t("common.edit", "Edit")}
            </MenuItem>
          </>
        )}
        <MenuItem
          icon={<BookPlus />}
          onSelect={() => {
            setAlbumError(null);
            setAlbumOpen(true);
          }}
        >
          {t("exportModal.addToAlbum", { defaultValue: "Add to album" })}
        </MenuItem>
        <MenuItem icon={<Images />} onSelect={onFindSimilar}>
          {t("assets.mediaViewer.similar", "Similar")}
        </MenuItem>
        <MenuItem
          icon={<SquareArrowOutUpRight />}
          disabled={!originalUrl}
          onSelect={() => window.open(originalUrl, "_blank", "noopener,noreferrer")}
        >
          {t("exportModal.viewOriginal", { defaultValue: "View Original in New Tab" })}
        </MenuItem>
        <MenuItem icon={<RefreshCw />} onSelect={() => reprocess.setOpen(true)}>
          {t("exportModal.retryProcessing", { defaultValue: "Retry Processing" })}
        </MenuItem>
        <MenuSeparator />
        <MenuItem
          danger
          icon={<Trash2 />}
          disabled={!deleteTarget || isDeleting}
          onSelect={() => {
            setDeleteReady(false);
            setDeleteError(null);
            setDeleteOpen(true);
          }}
        >
          {t("delete.confirm")}
        </MenuItem>
      </Menu>

      {exportAsset && (
        <AssetExportDialog
          key={exportAsset.asset_id}
          asset={exportAsset}
          onClose={() => setExportAsset(null)}
        />
      )}
      <RetryProcessingDialog controller={reprocess} />

      <CreateShareLinkModal
        open={shareAsset !== null}
        onClose={() => setShareAsset(null)}
        sourceKind="asset_snapshot"
        assetIds={shareAsset?.asset_id ? [shareAsset.asset_id] : undefined}
        defaultTitle={shareAsset?.original_filename ?? undefined}
      />

      <Dialog
        open={deleteOpen}
        onOpenChange={(next) => {
          setDeleteOpen(next);
          if (!next) setDeleteReady(false);
        }}
        title={t("delete.confirmTitle")}
        description={t("delete.confirmMessage", {
          filename: deleteTarget?.original_filename || t("delete.thisAsset"),
        })}
        dismissible={!isDeleting}
        error={deleteError ? <Alert tone="danger">{deleteError}</Alert> : undefined}
        primaryAction={{
          label: isDeleting ? t("delete.deleting") : t("delete.confirm"),
          variant: "danger",
          pending: isDeleting,
          disabled: !deleteReady,
          onClick: () => void handleDelete(),
        }}
      >
        {deleteOpen && deleteTarget?.asset_id && (
          <AssetDeleteImpact assetIds={[deleteTarget.asset_id]} onReady={setDeleteReady} />
        )}
      </Dialog>

      <Dialog
        open={albumOpen}
        onOpenChange={setAlbumOpen}
        title={t("assets.assetsPageHeader.addToAlbumModal.title", { defaultValue: "Add to Album" })}
        dismissible={albumPendingId === null}
        error={albumError ? <Alert tone="danger">{albumError}</Alert> : undefined}
      >
        {albumOptionsQuery.isPending ? (
          <p className="flex items-center gap-2 text-body text-fg-muted">
            <Spinner size={16} />
          </p>
        ) : albums.length > 0 ? (
          <Group>
            {albums.map((album) => (
              <Row
                key={album.album_id}
                name={album.album_name}
                action={
                  <Button
                    size="sm"
                    pending={albumPendingId === album.album_id}
                    disabled={albumPendingId !== null}
                    onClick={() => void handleSelectAlbum(album.album_id!)}
                  >
                    {t("assets.viewer.addToAlbum", "Add")}
                  </Button>
                }
              />
            ))}
          </Group>
        ) : (
          <p className="text-body text-fg-muted">
            {t("assets.assetsPageHeader.addToAlbumModal.noAlbumsFound", {
              defaultValue: "No albums found",
            })}
          </p>
        )}
      </Dialog>
    </>
  );
}
