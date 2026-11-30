import { Alert, Dialog, Skeleton } from "@lumilio/ui";
import { SpecStrip } from "@/components/ledger";
import { useI18n } from "@/lib/i18n.tsx";
import { useProcessingDiagnostics } from "../../api/useProcessing";
import { QueueList } from "./QueueList";

/** River delivery records: execution attempts, never file progress. Read only while open. */
export function DiagnosticsDialog({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t, i18n } = useI18n();
  const query = useProcessingDiagnostics(open);
  const data = query.data;
  const format = (value: number) => new Intl.NumberFormat(i18n.language).format(value);
  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      size="lg"
      title={t("monitor.processing.diagnostics.title", "Diagnostics")}
      description={t(
        "monitor.diagnostics.description",
        "Delivery attempts of the background queues. These are not file progress.",
      )}
      cancelLabel={t("common.close", "Close")}
      error={
        query.isError ? (
          <Alert tone="warning">
            {t("monitor.diagnostics.failed", "Diagnostics could not be read.")}
          </Alert>
        ) : undefined
      }
    >
      {data ? (
        <div className="flex flex-col gap-5">
          <SpecStrip
            items={[
              {
                label: t("monitor.delivery.active", "Active deliveries"),
                value: format(
                  (data.available ?? 0) +
                    (data.scheduled ?? 0) +
                    (data.running ?? 0) +
                    (data.retryable ?? 0),
                ),
              },
              {
                label: t("monitor.delivery.completed", "Completed deliveries"),
                value: format(data.completed ?? 0),
              },
              {
                label: t("monitor.delivery.discarded", "Discarded deliveries"),
                value: format(data.discarded ?? 0),
              },
              {
                label: t("monitor.delivery.cancelled", "Cancelled deliveries"),
                value: format(data.cancelled ?? 0),
              },
            ]}
          />
          <QueueList queues={data.queues ?? []} />
        </div>
      ) : query.isError ? null : (
        <div aria-busy="true" className="flex flex-col gap-2">
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-16 w-full" />
        </div>
      )}
    </Dialog>
  );
}
