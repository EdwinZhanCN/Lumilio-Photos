import { useState } from "react";
import { Alert, Checkbox, Dialog } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { localizeProblem } from "@/lib/http-commons/problem";
import type { LumenCapability, LumenCoverage } from "../../model/lumenMap";
import { capabilityLabel } from "./capabilityLabels";

interface ReindexDialogProps {
  capability: LumenCapability | null;
  coverage: LumenCoverage | undefined;
  /** Reindex jobs already queued. */
  queuedJobs: number;
  pending: boolean;
  error: unknown;
  onClose: () => void;
  onConfirm: (capability: LumenCapability, missingOnly: boolean) => void;
}

/**
 * Reindexing reads assets again. By default only the ones not yet understood
 * are read; the checkbox widens it to every asset.
 */
export function ReindexDialog({
  capability,
  coverage,
  queuedJobs,
  pending,
  error,
  onClose,
  onConfirm,
}: ReindexDialogProps) {
  const { t } = useI18n();
  const [everything, setEverything] = useState(false);
  const total = coverage?.total ?? 0;
  const missing = Math.max(total - (coverage?.understood ?? 0), 0);
  const label = capability ? capabilityLabel[capability](t) : "";

  return (
    <Dialog
      open={capability !== null}
      onOpenChange={(open) => {
        if (!open) {
          setEverything(false);
          onClose();
        }
      }}
      title={t("monitor.lumen.reindex.title", "Reindex {{capability}}", { capability: label })}
      description={
        everything
          ? t("monitor.lumen.reindex.all", {
              count: total,
              defaultValue: "Lumen will read all {{count}} assets again.",
            })
          : t("monitor.lumen.reindex.missing", {
              count: missing,
              defaultValue: "Lumen will read the {{count}} assets it has not read yet.",
            })
      }
      size="sm"
      dismissible={!pending}
      error={
        error ? (
          <Alert tone="danger">
            {localizeProblem(
              error,
              t,
              t("monitor.lumen.reindex.failed", "Reindexing could not be started. Try again."),
            )}
          </Alert>
        ) : undefined
      }
      cancelLabel={t("common.cancel", "Cancel")}
      primaryAction={{
        label: t("monitor.lumen.reindex.confirm", "Start reindexing"),
        pending,
        disabled: capability === null,
        onClick: () => {
          if (capability) onConfirm(capability, !everything);
        },
      }}
    >
      <div className="flex flex-col gap-3">
        {queuedJobs > 0 ? (
          <Alert tone="warning">
            {t("monitor.lumen.reindex.queued", {
              count: queuedJobs,
              defaultValue: "{{count}} reindex jobs are already queued.",
            })}
          </Alert>
        ) : null}
        <Checkbox
          checked={everything}
          disabled={pending}
          onCheckedChange={setEverything}
          label={t(
            "monitor.lumen.reindex.everything",
            "Read every asset again, not only the missing ones",
          )}
        />
      </div>
    </Dialog>
  );
}
