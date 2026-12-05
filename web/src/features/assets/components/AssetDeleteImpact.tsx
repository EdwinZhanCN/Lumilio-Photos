import { useEffect } from "react";
import { Alert, Button, Spinner } from "@lumilio/ui";
import { DefinitionList, SpecStrip } from "@/components/ledger";
import { useAssetDeleteImpact } from "../api/useAssetDeleteImpact";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n";
import { formatBytes } from "@/lib/utils/formatters";

/** Catalog preview only; the delete command rechecks every file before moving. */
export function AssetDeleteImpact({
  assetIds,
  onReady,
}: {
  assetIds: string[];
  onReady: (ready: boolean) => void;
}) {
  const { t } = useI18n();
  const query = useAssetDeleteImpact(assetIds);
  useEffect(() => {
    onReady(query.isSuccess && Boolean(query.data));
  }, [query.data, query.isSuccess, onReady]);
  if (query.isError)
    return (
      <Alert
        tone="danger"
        action={
          <Button size="sm" onClick={() => void query.refetch()}>
            {t("common.retry", "Retry")}
          </Button>
        }
      >
        {localizeAPIProblem(
          query.error,
          t,
          t("assets.lifecycle.previewFailed", "The deletion preview could not be loaded."),
        )}
      </Alert>
    );
  if (!query.data) {
    return (
      <p className="flex items-center gap-2 text-body text-fg-muted">
        <Spinner label={null} />
        {t("common.loading", "Loading")}
      </p>
    );
  }
  const impact = query.data;
  return (
    <div className="flex flex-col gap-3">
      <SpecStrip
        items={[
          { label: t("assets.lifecycle.impactAssets", "Assets"), value: impact.assets },
          { label: t("assets.lifecycle.impactFiles", "Files"), value: impact.files },
          {
            label: t("assets.lifecycle.impactSize", "Size"),
            value: formatBytes(impact.bytes ?? 0),
          },
        ]}
      />
      <DefinitionList
        labelWidth={120}
        items={[
          {
            label: t("assets.lifecycle.repositoriesLabel", "Repositories"),
            value: impact.repositories?.map((repo) => repo.name).join(", "),
          },
        ]}
      />
      <p className="text-body text-fg-muted">
        {t(
          "assets.lifecycle.retention",
          "Files move to the Trash and can be restored for {{days}} days. After that they are permanently deleted.",
          { days: impact.retention_days },
        )}
      </p>
    </div>
  );
}
