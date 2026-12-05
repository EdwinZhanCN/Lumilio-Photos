import { DefinitionList } from "@/components/ledger";
import { Dialog } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import type { ProcessingItem, ProcessingStage } from "../../api/useProcessing";
import { reasonLabel, stageLabel } from "../../model/stageVocabulary";
import { formatDiagnosticTime } from "../../model/time";

/** What the Server records about one failed file: the stage, the reason, the attempts. */
export function FailureDetails({
  stage,
  item,
  onClose,
}: {
  stage: ProcessingStage;
  item: ProcessingItem | null;
  onClose: () => void;
}) {
  const { t, i18n } = useI18n();
  return (
    <Dialog
      open={item !== null}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={item?.label ?? ""}
      description={t("monitor.processing.details.description", "Why this file did not finish.")}
      cancelLabel={t("common.close", "Close")}
    >
      {item ? (
        <DefinitionList
          labelWidth={120}
          items={[
            {
              label: t("monitor.processing.details.stage", "Stage"),
              value: stageLabel(t, stage.id),
            },
            {
              label: t("monitor.processing.details.reason", "Reason"),
              value: reasonLabel(t, item.reason_code),
            },
            {
              label: t("monitor.processing.details.attempts", "Attempts"),
              value: item.attempts ?? null,
            },
            {
              label: t("monitor.processing.details.lastAttempt", "Last attempt"),
              value: item.updated_at
                ? formatDiagnosticTime(item.updated_at, "", {
                    language: i18n.language,
                    dateStyle: "medium",
                  })
                : null,
            },
            {
              label: t("monitor.processing.details.assetId", "Asset ID"),
              value: item.asset_id ? (
                <span className="font-mono text-mono">{item.asset_id}</span>
              ) : null,
            },
          ]}
        />
      ) : null}
    </Dialog>
  );
}
