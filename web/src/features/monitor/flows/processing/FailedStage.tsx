import { useState } from "react";
import { RefreshCcw } from "lucide-react";
import { Button } from "@lumilio/ui";
import { Row } from "@/components/ledger";
import { useMessage } from "@/features/notifications";
import { useI18n } from "@/lib/i18n.tsx";
import {
  useProcessingStageItems,
  useRetryProcessingItem,
  useRetryProcessingStage,
  type ProcessingItem,
  type ProcessingStage,
} from "../../api/useProcessing";
import { stageCount } from "../../model/stageCounts";
import {
  STAGE_TASK,
  isRetryableStageId,
  reasonLabel,
  stageLabel,
} from "../../model/stageVocabulary";
import { FailureDetails } from "./FailureDetails";

const PAGE = 5;

/**
 * One failing stage in the attention group: a row for the stage with its
 * whole-stage retry, then a row per failed file with its reason in plain
 * words, Retry, and Details. If the files cannot be listed the stage row
 * still says how many failed and offers the stage retry.
 */
export function FailedStage({ stage }: { stage: ProcessingStage }) {
  const { t } = useI18n();
  const showMessage = useMessage();
  const [limit, setLimit] = useState(PAGE);
  const [details, setDetails] = useState<ProcessingItem | null>(null);
  const items = useProcessingStageItems(stage.id, "failed", limit);
  const retryStage = useRetryProcessingStage();
  const retryItem = useRetryProcessingItem();
  const task = stage.id ? STAGE_TASK[stage.id] : undefined;
  const failed = stage.failed ?? 0;

  const retryFailed = () =>
    showMessage("error", t("monitor.processing.retryFailed", "Retry could not be started."));

  const retryAll = async () => {
    if (!isRetryableStageId(stage.id)) return;
    try {
      const result = await retryStage.mutateAsync({ params: { path: { stage: stage.id } } });
      showMessage(
        "success",
        t("monitor.processing.retryAccepted", "{{count}} queued for retry", {
          count: result.accepted ?? 0,
        }),
      );
    } catch {
      retryFailed();
    }
  };

  const retryOne = async (item: ProcessingItem) => {
    if (!task || !item.asset_id) return;
    try {
      await retryItem.mutateAsync({
        params: { path: { id: item.asset_id } },
        body: { tasks: [task] },
      });
    } catch {
      retryFailed();
    }
  };

  const stagePending = retryStage.isPending && retryStage.variables?.params.path.stage === stage.id;

  return (
    <>
      <Row
        name={stageLabel(t, stage.id)}
        description={t("monitor.processing.stageFailed", "{{what}} failed.", {
          what: stageCount(t, stage.unit, failed),
        })}
        action={
          stage.retryable && isRetryableStageId(stage.id) ? (
            <Button
              size="sm"
              pending={stagePending}
              leadingIcon={<RefreshCcw aria-hidden />}
              onClick={() => void retryAll()}
            >
              {t("monitor.processing.retryAll", "Retry all")}
            </Button>
          ) : undefined
        }
      />
      {items.isLoading ? (
        <Row name={<span className="text-fg-muted">{t("common.loading", "Loading")}</span>} />
      ) : items.isError ? (
        <Row
          name={
            <span className="text-fg-muted">
              {t("monitor.processing.itemsFailed", "The failed files could not be listed.")}
            </span>
          }
          action={
            <Button size="sm" onClick={() => void items.refetch()}>
              {t("common.retry", "Retry")}
            </Button>
          }
        />
      ) : (
        (items.data?.items ?? []).map((item) => (
          <Row
            key={item.subject_id}
            name={item.label ?? t("common.unknown", "Unknown")}
            description={reasonLabel(t, item.reason_code)}
            action={
              <>
                {task && item.asset_id ? (
                  <Button
                    size="sm"
                    pending={
                      retryItem.isPending && retryItem.variables?.params.path.id === item.asset_id
                    }
                    onClick={() => void retryOne(item)}
                  >
                    {t("common.retry", "Retry")}
                  </Button>
                ) : null}
                <Button size="sm" variant="ghost" onClick={() => setDetails(item)}>
                  {t("monitor.processing.detailsAction", "Details")}
                </Button>
              </>
            }
          />
        ))
      )}
      {items.data?.next_cursor ? (
        <Row
          name={
            <span className="text-fg-muted">
              {t("monitor.processing.moreFailed", "More failed files")}
            </span>
          }
          action={
            <Button
              size="sm"
              variant="ghost"
              onClick={() => setLimit((n) => Math.min(n + PAGE, 50))}
            >
              {t("monitor.processing.showMore", "Show more")}
            </Button>
          }
        />
      ) : null}
      <FailureDetails stage={stage} item={details} onClose={() => setDetails(null)} />
    </>
  );
}
