import { useMessage } from "@/features/notifications";
import { RotateCcw } from "lucide-react";
import { Alert, Button } from "@lumilio/ui";
import { localizeAPIProblem, normalizeProblem } from "@/lib/http-commons/problem";
import { useAssetLifecycle } from "@/lib/assets/useAssetLifecycle";
import { useI18n } from "@/lib/i18n";

/** Presentation of the typed availability Problem; catalog metadata stays readable. */
export function AssetAvailabilityNotice({
  error,
  assetId,
  onRetry,
}: {
  error: unknown;
  assetId: string;
  onRetry?: () => void;
}) {
  const { t } = useI18n();
  const { restore } = useAssetLifecycle();
  const showMessage = useMessage();
  const handleRestore = async () => {
    try {
      const result = await restore.mutateAsync({ body: { asset_ids: [assetId] } });
      if (result.renamed?.length)
        showMessage(
          "info",
          t(
            "assets.lifecycle.restoredNames",
            "Occupied paths were preserved. Restored files: {{paths}}",
            { paths: result.renamed.map((file) => file.restored_path).join(", ") },
          ),
        );
    } catch {
      /* The structured failure is rendered below. */
    }
  };
  const problem = normalizeProblem(error);
  const trashed =
    problem.kind === "problem" && problem.type === "https://lumilio.org/problems/asset/trashed";
  return (
    <div
      role="status"
      className="flex h-full min-h-64 w-full flex-col items-start justify-center gap-4 px-8 py-8 sm:items-center sm:text-center"
    >
      <p className="max-w-md text-body text-on-media">
        {localizeAPIProblem(
          error,
          t,
          t("assets.lifecycle.unavailable", "The original is unavailable."),
        )}
      </p>
      {(trashed || onRetry) && (
        <div className="flex items-center gap-2">
          {trashed && (
            <Button
              variant="ink"
              leadingIcon={<RotateCcw />}
              pending={restore.isPending}
              onClick={() => void handleRestore()}
            >
              {t("assets.lifecycle.restore", "Restore")}
            </Button>
          )}
          {onRetry && <Button onClick={onRetry}>{t("common.retry", "Retry")}</Button>}
        </div>
      )}
      {restore.error && (
        <Alert tone="danger" className="max-w-md text-left">
          {localizeAPIProblem(
            restore.error,
            t,
            t("assets.lifecycle.actionFailed", "The lifecycle action could not be completed."),
          )}
        </Alert>
      )}
    </div>
  );
}
