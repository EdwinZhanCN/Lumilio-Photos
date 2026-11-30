import { useState, type ReactNode } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { Skeleton } from "@lumilio/ui";
import { TablePage } from "@/components/page";
import { CollectionState, EmptyState, LoadMore } from "@/components/collection";
import { useI18n } from "@/lib/i18n.tsx";
import { useMessage } from "@/features/notifications";
import { localizeAPIProblem, readProblemResponse } from "@/lib/http-commons/problem";
import { usePublicShareView } from "../../api/usePublicShareView";
import { PublicShareHeader } from "./PublicShareHeader";
import { PublicShareGrid } from "./PublicShareGrid";
import { PublicShareLightbox } from "./PublicShareLightbox";
import { shareUrls } from "../../model/shareUrls";
import { filenameFromContentDisposition, triggerBlobDownload } from "../../model/downloadBlob";

/** The colour-fan mark and the product name, small, at the foot of the page. */
function ShareFooter(): ReactNode {
  const { t } = useI18n();
  return (
    <footer className="flex items-center gap-2 py-8 text-caption text-fg-subtle">
      <img src="/logo.png" alt="" className="size-4 shrink-0 object-contain" />
      {t("share.public.footer", "Shared with Lumilio Photos")}
    </footer>
  );
}

/**
 * Public, unauthenticated share viewer mounted at /s/:token (and
 * /s/:token/:assetId for the lightbox). Rendered outside the authenticated
 * app shell, so it never shows the sidebar, navbar, or chat dock and never
 * makes authenticated API calls. It follows the visitor's system theme: the
 * app-wide theme effects wrap every route and default to following the system.
 */
export function PublicShare(): ReactNode {
  const { token, assetId } = useParams<{ token: string; assetId?: string }>();
  const navigate = useNavigate();
  const { t } = useI18n();
  const showMessage = useMessage();
  const view = usePublicShareView(token);
  const [isDownloading, setIsDownloading] = useState(false);

  const handleDownloadAll = async () => {
    if (!token) return;
    setIsDownloading(true);
    try {
      const response = await fetch(shareUrls.getDownloadUrl(token), {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({}),
      });
      if (!response.ok) {
        throw await readProblemResponse(response);
      }
      const blob = await response.blob();
      const filename =
        filenameFromContentDisposition(response.headers.get("content-disposition")) ??
        "lumilio-share.zip";
      triggerBlobDownload(blob, filename);
    } catch (error) {
      console.error("Failed to download share:", error);
      showMessage(
        "error",
        localizeAPIProblem(
          error,
          t,
          t("share.public.header.downloadError", "Download failed. Please try again."),
        ),
      );
    } finally {
      setIsDownloading(false);
    }
  };

  if (!token || view.notFound) {
    return (
      <div className="min-h-dvh bg-bg px-4 py-16 text-fg sm:px-6">
        <p className="text-title">
          {t("share.public.unavailable.title", "This link is no longer available.")}
        </p>
        <ShareFooter />
      </div>
    );
  }

  const status = view.isLoading
    ? "loading"
    : view.isAssetsError
      ? "error"
      : view.assets.length === 0
        ? "empty"
        : "ready";

  return (
    <div className="h-dvh">
      <TablePage
        header={
          view.isMetadataLoading ? (
            <Skeleton className="h-8 w-56" />
          ) : (
            <PublicShareHeader
              title={view.metadata?.title ?? ""}
              description={view.metadata?.description}
              assetCount={view.metadata?.asset_count ?? view.total}
              expiresAt={view.metadata?.expires_at}
              allowDownload={view.metadata?.allow_download ?? false}
              onDownloadAll={handleDownloadAll}
              isDownloading={isDownloading}
            />
          )
        }
      >
        <CollectionState
          status={status}
          loading={<Skeleton className="h-64 w-full" />}
          empty={<EmptyState title={t("share.public.grid.empty", "This share has no assets.")} />}
          error={{
            message: t("share.public.grid.error", "The assets could not be loaded."),
            onRetry: view.refetchAssets,
          }}
        >
          <PublicShareGrid
            token={token}
            assets={view.assets}
            onOpen={(id) => navigate(`/s/${token}/${id}`)}
          />
          {view.hasMore ? (
            <LoadMore
              status={view.isLoadingMore ? "pending" : view.isLoadMoreError ? "error" : "idle"}
              onLoadMore={() => void view.fetchMore()}
            />
          ) : null}
        </CollectionState>
        <ShareFooter />
      </TablePage>

      {assetId && (
        <PublicShareLightbox
          token={token}
          assets={view.assets}
          activeAssetId={assetId}
          onNavigate={(id) => navigate(`/s/${token}/${id}`, { replace: true })}
          onClose={() => navigate(`/s/${token}`)}
          allowDownload={view.metadata?.allow_download ?? false}
          includeOriginals={view.metadata?.include_originals ?? false}
        />
      )}
    </div>
  );
}

export default PublicShare;
