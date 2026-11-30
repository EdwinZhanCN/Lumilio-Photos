import { useCallback, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import {
  Bird,
  FolderMinus,
  MoreHorizontal,
  Pencil,
  RefreshCcw,
  Share2,
  Trash2,
} from "lucide-react";
import {
  Alert,
  ConfirmDialog,
  IconButton,
  InlineEdit,
  Menu,
  MenuItem,
  MenuSeparator,
} from "@lumilio/ui";
import { PageHeader, TablePage } from "@/components/page";
import { CollectionState } from "@/components/collection";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { AssetBrowser, AssetBrowserScope } from "@/features/assets";
import { WorkerProvider } from "@/contexts/WorkerProvider";
import { $api } from "@/lib/http-commons/queryClient";
import { localizeProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import { useMessage } from "@/features/notifications";
import type { AssetsBulkActionContext, AssetsBulkActionItem } from "@/lib/assets/bulkActions";
import {
  CreateShareLinkModal,
  createShareSelectedBulkAction,
  type ShareSourceKind,
} from "@/features/share";
import { ALBUMS_QUERY_KEY } from "../../api/useAlbums";
import AlbumFormModal from "./components/AlbumFormModal";

const AlbumAssetsContent = () => {
  const { t, i18n } = useI18n();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const showMessage = useMessage();
  const { albumId } = useParams<{ albumId: string }>();
  const [isEditOpen, setIsEditOpen] = useState(false);
  const [isDeleteOpen, setIsDeleteOpen] = useState(false);
  const [deleteFailure, setDeleteFailure] = useState<unknown>(null);
  const [shareRequest, setShareRequest] = useState<{
    sourceKind: ShareSourceKind;
    assetIds?: string[];
    sourceRef?: string;
  } | null>(null);
  const albumIdNumber = albumId ? Number(albumId) : 0;

  // An album intentionally spans repositories, so the browse scope never
  // filters its detail or members.
  const albumQuery = $api.useQuery(
    "get",
    "/api/v1/albums/{id}",
    { params: { path: { id: albumIdNumber } } },
    { enabled: !!albumId },
  );
  const album = albumQuery.data;
  const fallbackName = t("collections.albumDetails.fallbackName", "Album");
  const albumName = album?.album_name || fallbackName;

  useBreadcrumbs([
    { label: t("collections.albums", "Albums"), to: "/collections/albums" },
    { label: albumName },
  ]);

  const isBioAlbum = album?.album_type === "bio";
  const updateAlbumMutation = $api.useMutation("put", "/api/v1/albums/{id}");
  const deleteAlbumMutation = $api.useMutation("delete", "/api/v1/albums/{id}");
  const rebuildBioClipMutation = $api.useMutation("post", "/api/v1/albums/{id}/bioclip/rebuild");
  const removeAssetFromAlbumMutation = $api.useMutation(
    "delete",
    "/api/v1/albums/{id}/assets/{assetId}",
  );

  const invalidateAlbumAssets = useCallback(async () => {
    await queryClient.invalidateQueries({
      predicate: (query) => {
        const key = query.queryKey;
        if (!Array.isArray(key)) return false;

        const path = key[1];
        return (
          path === "/api/v1/assets/list" ||
          path === "/api/v1/assets/search" ||
          path === "/api/v1/albums/{id}"
        );
      },
    });
  }, [queryClient]);

  const renameAlbum = useCallback(
    async (next: string) => {
      if (!album || !albumIdNumber) return;
      try {
        await updateAlbumMutation.mutateAsync({
          params: { path: { id: albumIdNumber } },
          body: {
            album_name: next.trim(),
            description: album.description ?? "",
            album_type: album.album_type === "bio" ? "bio" : "default",
          },
        });
      } catch (error) {
        throw new Error(
          localizeProblem(
            error,
            t,
            t("collections.albumDetails.renameError", "The album could not be renamed."),
          ),
        );
      }
      await queryClient.invalidateQueries({ queryKey: ALBUMS_QUERY_KEY });
      await queryClient.invalidateQueries({ queryKey: ["get", "/api/v1/albums/{id}"] });
    },
    [album, albumIdNumber, queryClient, t, updateAlbumMutation],
  );

  const handleRebuildBioClip = useCallback(async () => {
    if (!albumIdNumber || !isBioAlbum) return;
    try {
      const response = await rebuildBioClipMutation.mutateAsync({
        params: { path: { id: albumIdNumber } },
        body: {},
      });
      await queryClient.invalidateQueries({ queryKey: ["get", "/api/v1/assets/indexing/stats"] });
      showMessage(
        "success",
        t("collections.albumDetails.bioClip.success", { count: response?.queued_assets ?? 0 }),
      );
    } catch (error) {
      console.error("Failed to rebuild BioCLIP for album:", error);
      showMessage("error", t("collections.albumDetails.bioClip.error"));
    }
  }, [albumIdNumber, isBioAlbum, queryClient, rebuildBioClipMutation, showMessage, t]);

  const confirmDelete = useCallback(async () => {
    if (!albumIdNumber) return;
    setDeleteFailure(null);
    try {
      await deleteAlbumMutation.mutateAsync({ params: { path: { id: albumIdNumber } } });
      await queryClient.invalidateQueries({ queryKey: ALBUMS_QUERY_KEY });
      showMessage("success", t("collections.messages.deleteSuccess", "Album deleted."));
      setIsDeleteOpen(false);
      void navigate("/collections/albums");
    } catch (error) {
      console.error("Failed to delete album:", error);
      setDeleteFailure(error);
    }
  }, [albumIdNumber, deleteAlbumMutation, navigate, queryClient, showMessage, t]);

  const bulkActions = useCallback(
    (context: AssetsBulkActionContext): AssetsBulkActionItem[] => [
      createShareSelectedBulkAction(
        t("assets.assetsPageHeader.bulkActions.share.label", "Share"),
        (assetIds) => setShareRequest({ sourceKind: "asset_snapshot", assetIds }),
      ),
      {
        id: "remove-from-current-album",
        label: t("collections.albumDetails.bulkActions.removeFromAlbum.label", {
          defaultValue: "Remove from this album",
        }),
        icon: <FolderMinus size={16} />,
        tone: "danger",
        requiresConfirmation: true,
        confirmationTitle: t("collections.albumDetails.bulkActions.removeFromAlbum.confirmTitle", {
          defaultValue: "Remove selected assets from this album?",
        }),
        confirmationMessage: t(
          "collections.albumDetails.bulkActions.removeFromAlbum.confirmMessage",
          {
            count: context.affectedAssetCount,
            defaultValue:
              "{{count}} selected assets will be removed from this album. Original assets remain in their Repositories.",
          },
        ),
        disabled: !albumIdNumber,
        onRun: async (context) => {
          if (!albumIdNumber || context.selectedAssetIds.length === 0) return;

          try {
            await Promise.all(
              context.selectedAssetIds.map((assetId) =>
                removeAssetFromAlbumMutation.mutateAsync({
                  params: { path: { id: albumIdNumber, assetId } },
                  body: {},
                }),
              ),
            );
            context.clearSelection();
            await invalidateAlbumAssets();
            showMessage(
              "success",
              t("collections.albumDetails.bulkActions.removeFromAlbum.success", {
                count: context.affectedAssetCount,
              }),
            );
          } catch (error) {
            console.error("Failed to remove selected assets from album:", error);
            showMessage("error", t("collections.albumDetails.bulkActions.removeFromAlbum.error"));
            throw error;
          }
        },
      },
    ],
    [albumIdNumber, invalidateAlbumAssets, removeAssetFromAlbumMutation, showMessage, t],
  );

  const createdOn = album?.created_at
    ? new Intl.DateTimeFormat(i18n.resolvedLanguage || i18n.language, {
        dateStyle: "long",
      }).format(new Date(album.created_at))
    : null;
  const facts = album?.description?.trim()
    ? album.description
    : createdOn
      ? t("collections.albumDetails.created", {
          date: createdOn,
          defaultValue: "Created {{date}}.",
        })
      : undefined;

  const header = (
    <PageHeader
      eyebrow={isBioAlbum ? t("collections.albumDetails.bioClip.badge", "Field guide") : undefined}
      title={
        album ? (
          <div
            className="max-w-full"
            style={{ width: `${Math.max((album.album_name ?? "").length + 3, 8)}ch` }}
          >
            <InlineEdit
              className="-ml-2 text-page! [&_input]:text-page"
              value={album.album_name ?? ""}
              onCommit={renameAlbum}
              aria-label={t("collections.albumDetails.rename", "Album name")}
              validate={(next) =>
                next.trim()
                  ? null
                  : t("collections.albumDetails.nameRequired", "An album needs a name.")
              }
            />
          </div>
        ) : (
          albumName
        )
      }
      count={album?.asset_count}
      facts={facts}
      actions={
        <Menu
          align="end"
          trigger={
            <IconButton
              label={t("common.moreActions", "More actions")}
              icon={<MoreHorizontal />}
              disabled={!album}
            />
          }
        >
          <MenuItem icon={<Pencil />} onSelect={() => setIsEditOpen(true)}>
            {t("collections.albumDetails.editDetails", "Edit details")}
          </MenuItem>
          <MenuItem
            icon={<Share2 />}
            onSelect={() =>
              setShareRequest({ sourceKind: "album", sourceRef: String(albumIdNumber) })
            }
          >
            {t("collections.albumDetails.shareAction", "Share")}
          </MenuItem>
          {isBioAlbum ? (
            <MenuItem
              icon={rebuildBioClipMutation.isPending ? <RefreshCcw /> : <Bird />}
              disabled={rebuildBioClipMutation.isPending}
              onSelect={() => void handleRebuildBioClip()}
            >
              {rebuildBioClipMutation.isPending
                ? t("collections.albumDetails.bioClip.running", "Queueing...")
                : t("collections.albumDetails.bioClip.action", "Run field guide recognition")}
            </MenuItem>
          ) : null}
          <MenuSeparator />
          <MenuItem
            danger
            icon={<Trash2 />}
            onSelect={() => {
              setDeleteFailure(null);
              setIsDeleteOpen(true);
            }}
          >
            {t("collections.albumDetails.delete", "Delete album")}
          </MenuItem>
        </Menu>
      }
    />
  );

  return (
    <TablePage header={header} scroll="content">
      <CollectionState
        status={albumQuery.isError ? "error" : "ready"}
        empty={null}
        error={{
          message: localizeProblem(
            albumQuery.error,
            t,
            t("collections.albumDetails.loadError", "This album could not be loaded."),
          ),
          onRetry: () => void albumQuery.refetch(),
        }}
      >
        <AssetBrowser
          embedded
          constraint={{ album_id: albumIdNumber }}
          viewKey={`album:${albumId}`}
          bulkActions={bulkActions}
          hiddenBulkActions={["delete-assets"]}
        />
      </CollectionState>
      <AlbumFormModal
        open={isEditOpen}
        mode="edit"
        album={album}
        onClose={() => setIsEditOpen(false)}
      />
      <ConfirmDialog
        open={isDeleteOpen}
        onOpenChange={setIsDeleteOpen}
        tone="danger"
        title={t("collections.albumDetails.deleteTitle", {
          name: albumName,
          defaultValue: "Delete {{name}}?",
        })}
        description={t(
          "collections.albumDetails.deleteDescription",
          "The album is removed. Its assets stay in their Repositories.",
        )}
        confirmLabel={t("collections.albumDetails.deleteConfirm", {
          name: albumName,
          defaultValue: "Delete {{name}}",
        })}
        pending={deleteAlbumMutation.isPending}
        error={
          deleteFailure ? (
            <Alert tone="danger">
              {localizeProblem(
                deleteFailure,
                t,
                t("collections.messages.deleteError", "The album could not be deleted."),
              )}
            </Alert>
          ) : undefined
        }
        onConfirm={() => void confirmDelete()}
      />
      <CreateShareLinkModal
        open={shareRequest !== null}
        onClose={() => setShareRequest(null)}
        sourceKind={shareRequest?.sourceKind ?? "asset_snapshot"}
        assetIds={shareRequest?.assetIds}
        sourceRef={shareRequest?.sourceRef}
        defaultTitle={shareRequest?.sourceKind === "album" ? album?.album_name : undefined}
      />
    </TablePage>
  );
};

const AlbumDetails = () => {
  const { albumId } = useParams<{ albumId: string }>();

  return (
    <WorkerProvider>
      <AssetBrowserScope
        key={`album:${albumId}`}
        scopeId={`album:${albumId}`}
        basePath={`/collections/${albumId}`}
      >
        <AlbumAssetsContent />
      </AssetBrowserScope>
    </WorkerProvider>
  );
};

export default AlbumDetails;
