import { useMemo } from "react";
import { Navigate, useParams } from "react-router-dom";
import { PageHeader, TablePage } from "@/components/page";
import { WorkerProvider } from "@/contexts/WorkerProvider";
import { AssetBrowser, AssetBrowserScope, type AssetBrowseConstraint } from "@/features/assets";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { useBrowseScope } from "@/features/repositories";
import { useI18n } from "@/lib/i18n";
import { useTagAssetCount } from "../../api/useTagSummaries";
import { decodeTagKey } from "../../model/tagKey";

export default function TagDetails() {
  const { tagKey } = useParams<{ tagKey: string }>();
  const { t } = useI18n();
  const { scopedRepositoryId } = useBrowseScope();
  const identity = useMemo(() => decodeTagKey(tagKey), [tagKey]);
  const count = useTagAssetCount(identity?.tagName, identity?.source, scopedRepositoryId);

  const constraint: AssetBrowseConstraint = useMemo(
    () => ({
      tag_name: identity?.tagName,
      tag_source: identity?.source || undefined,
    }),
    [identity?.tagName, identity?.source],
  );

  useBreadcrumbs(
    identity
      ? [
          { label: t("collections.sections.tags", "Tags"), to: "/collections/tags" },
          { label: identity.tagName },
        ]
      : [],
  );

  if (!identity) {
    return <Navigate to="/collections/tags" replace />;
  }

  const basePath = `/collections/tags/${tagKey}`;

  return (
    <TablePage
      scroll="content"
      header={
        <PageHeader
          title={identity.tagName}
          count={count}
          facts={
            identity.source === "zeroshot"
              ? t("collections.tags.byAnalysis", "Added by image analysis.")
              : identity.source
                ? t("collections.tags.byYou", "Added by you.")
                : undefined
          }
        />
      }
    >
      <AssetBrowserScope scopeId={`collections:tags:${tagKey}`} basePath={basePath}>
        <WorkerProvider>
          <AssetBrowser
            title={identity.tagName}
            constraint={constraint}
            viewKey={`tag:${identity.tagName}:${identity.source}`}
          />
        </WorkerProvider>
      </AssetBrowserScope>
    </TablePage>
  );
}
