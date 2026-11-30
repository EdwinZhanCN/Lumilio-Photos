import { Navigate, useParams } from "react-router-dom";
import { useCallback, useMemo, useState } from "react";
import { PageHeader, TablePage } from "@/components/page";
import { WorkerProvider } from "@/contexts/WorkerProvider";
import { AssetBrowser, AssetBrowserScope, type AssetBrowseConstraint } from "@/features/assets";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { useBrowseScope } from "@/features/repositories";
import { useI18n } from "@/lib/i18n";
import { useTagAssetCount } from "../../api/useTagSummaries";
import { findUtilityClassifier, getUtilityClassifierTitle } from "../../model/utilityClassifiers";
import type { AssetsBulkActionContext, AssetsBulkActionItem } from "@/lib/assets/bulkActions";
import { CreateShareLinkModal, createShareSelectedBulkAction } from "@/features/share";

/** A classifier view (Documents, Receipts, Illustrations): a Table of the assets it tagged. */
export default function UtilityClassifierAlbum() {
  const { classifierSlug } = useParams<{ classifierSlug: string }>();
  const { t } = useI18n();
  const { scopedRepositoryId } = useBrowseScope();
  const classifier = findUtilityClassifier(classifierSlug);
  const count = useTagAssetCount(classifier?.tagName, "zeroshot", scopedRepositoryId);

  const constraint: AssetBrowseConstraint = useMemo(
    () => ({
      tag_name: classifier?.tagName,
      tag_source: "zeroshot",
    }),
    [classifier?.tagName],
  );

  const [shareAssetIds, setShareAssetIds] = useState<string[] | null>(null);
  const bulkActions = useCallback(
    (_context: AssetsBulkActionContext): AssetsBulkActionItem[] => [
      createShareSelectedBulkAction(
        t("assets.assetsPageHeader.bulkActions.share.label", "Share"),
        setShareAssetIds,
      ),
    ],
    [t],
  );

  useBreadcrumbs(
    classifier
      ? [
          {
            label: t("collections.sections.utilities", "Utilities"),
            to: "/collections/utilities",
          },
          { label: getUtilityClassifierTitle(t, classifier.slug) },
        ]
      : [],
  );

  if (!classifier) {
    return <Navigate to="/collections/utilities" replace />;
  }

  const title = getUtilityClassifierTitle(t, classifier.slug);
  const basePath = `/collections/utilities/${classifier.slug}`;

  return (
    <TablePage header={<PageHeader title={title} count={count} />} scroll="content">
      <AssetBrowserScope scopeId={`collections:utilities:${classifier.slug}`} basePath={basePath}>
        <WorkerProvider>
          <AssetBrowser
            title={title}
            constraint={constraint}
            viewKey={`utility:${classifier.slug}`}
            bulkActions={bulkActions}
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
}
