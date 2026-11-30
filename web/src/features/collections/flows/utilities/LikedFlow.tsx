import { useCallback, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { HeartOff } from "lucide-react";
import { PageHeader, TablePage } from "@/components/page";
import {
  AssetBrowser,
  AssetBrowserScope,
  useAssetActions,
  type AssetBrowseConstraint,
} from "@/features/assets";
import type { AssetsBulkActionContext, AssetsBulkActionItem } from "@/lib/assets/bulkActions";
import { WorkerProvider } from "@/contexts/WorkerProvider";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { useMessage } from "@/features/notifications";
import { useI18n } from "@/lib/i18n";
import { CreateShareLinkModal, createShareSelectedBulkAction } from "@/features/share";

const HIDDEN_LIKED_BULK_ACTIONS = ["set-liked"] as const;
// Keep the page constraint stable so the browse query definition is stable.
const LIKED_CONSTRAINT: AssetBrowseConstraint = { liked: true };

const LikedContent = () => {
  const { t } = useI18n();
  const title = t("collections.utilities.liked.title", "Favourites");
  useBreadcrumbs([{ label: title }]);
  const queryClient = useQueryClient();
  const showMessage = useMessage();
  const { batchUpdateAssets } = useAssetActions();
  const [shareAssetIds, setShareAssetIds] = useState<string[] | null>(null);

  const invalidateAssetLists = useCallback(async () => {
    await queryClient.invalidateQueries({
      predicate: (query) => {
        const key = query.queryKey;
        if (!Array.isArray(key)) return false;

        const path = key[1];
        return path === "/api/v1/assets/list" || path === "/api/v1/assets/search";
      },
    });
  }, [queryClient]);

  const bulkActions = useCallback(
    (context: AssetsBulkActionContext): AssetsBulkActionItem[] => [
      createShareSelectedBulkAction(
        t("assets.assetsPageHeader.bulkActions.share.label", "Share"),
        setShareAssetIds,
      ),
      {
        id: "unlike-assets",
        label: t("collections.utilities.liked.bulkActions.unlike.label", {
          count: context.affectedAssetCount,
        }),
        icon: <HeartOff size={16} />,
        requiresConfirmation: true,
        confirmationTitle: t("collections.utilities.liked.bulkActions.unlike.confirmTitle"),
        confirmationMessage: t("collections.utilities.liked.bulkActions.unlike.confirmMessage", {
          count: context.affectedAssetCount,
        }),
        onRun: async ({ selectedAssetIds, affectedAssetCount, clearSelection }) => {
          try {
            await batchUpdateAssets(
              selectedAssetIds.map((assetId) => ({
                assetId,
                updates: { liked: false },
              })),
            );
            await invalidateAssetLists();
            clearSelection();
            showMessage(
              "success",
              t("collections.utilities.liked.messages.unlikeSuccess", {
                count: affectedAssetCount,
              }),
            );
          } catch (error) {
            console.error("Failed to unlike selected assets:", error);
            showMessage("error", t("collections.utilities.liked.messages.unlikeError"));
            throw error;
          }
        },
      },
    ],
    [batchUpdateAssets, invalidateAssetLists, showMessage, t],
  );

  return (
    <TablePage header={<PageHeader title={title} />} scroll="content">
      <AssetBrowserScope scopeId="collections:liked" basePath="/collections/liked">
        <WorkerProvider>
          <AssetBrowser
            title={title}
            constraint={LIKED_CONSTRAINT}
            viewKey="collections:liked"
            bulkActions={bulkActions}
            hiddenBulkActions={HIDDEN_LIKED_BULK_ACTIONS}
          />
        </WorkerProvider>
      </AssetBrowserScope>
      <CreateShareLinkModal
        open={shareAssetIds !== null}
        onClose={() => setShareAssetIds(null)}
        sourceKind="asset_snapshot"
        assetIds={shareAssetIds ?? undefined}
      />
    </TablePage>
  );
};

export default LikedContent;
