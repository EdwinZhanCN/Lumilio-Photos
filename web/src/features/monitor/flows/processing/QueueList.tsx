import { useState } from "react";
import { Copy, TriangleAlert } from "lucide-react";
import { Badge, Button, Disclosure } from "@lumilio/ui";
import { DefinitionList, Group, Row, Timestamp } from "@/components/ledger";
import { useMessage } from "@/features/notifications";
import { copyText } from "@/lib/clipboard";
import { useI18n } from "@/lib/i18n.tsx";
import {
  buildDiagnosticText,
  getErrorStateLabels,
  getKindLabels,
  getQueueCopy,
  queueStatus,
  queueStatusLabel,
  unknownKindLabel,
} from "../../model/queueVocabulary";
import { formatDuration } from "../../model/time";
import type { QueueErrorSampleDTO, QueueSummaryDTO } from "../../types";

/**
 * The delivery queues, as rows: what each is, what remains, what needs a look,
 * and when it last moved. A queue with errors folds its samples below it.
 */
export function QueueList({ queues }: { queues: QueueSummaryDTO[] }) {
  const { t, i18n } = useI18n();
  if (queues.length === 0) {
    return (
      <p className="text-body text-fg-muted">
        {t("monitor.diagnostics.noQueues", "No background queues have recorded work yet.")}
      </p>
    );
  }
  const format = (value: number) => new Intl.NumberFormat(i18n.language).format(value);
  const copy = getQueueCopy(t);
  return (
    <div className="flex flex-col gap-4">
      {queues.map((queue) => {
        const name = queue.name ?? "";
        const known = copy[name];
        const status = queueStatus(queue);
        const remaining = queue.remaining_jobs ?? 0;
        const attention = queue.attention_jobs ?? 0;
        return (
          <div key={name} className="flex flex-col gap-2">
            <Group
              nameLabel={t("monitor.diagnostics.queue", "Queue")}
              columns={[
                {
                  label: t("monitor.diagnostics.remaining", "Remaining"),
                  align: "right",
                  width: 88,
                },
                {
                  label: t("monitor.diagnostics.attention", "Errors"),
                  align: "right",
                  width: 72,
                },
                { label: t("monitor.diagnostics.latest", "Latest activity"), width: 120 },
              ]}
            >
              <Row
                name={known?.name ?? t("monitor.diagnostics.otherQueue", "Other processing")}
                description={known?.description}
                mono={known ? undefined : name}
                cells={[
                  <span
                    key="r"
                    className={remaining === 0 ? "text-fg-faint tabular-nums" : "tabular-nums"}
                  >
                    {format(remaining)}
                  </span>,
                  <span
                    key="a"
                    className={attention === 0 ? "text-fg-faint tabular-nums" : "tabular-nums"}
                  >
                    {format(attention)}
                  </span>,
                  <Timestamp key="t" value={queue.latest_activity_at} />,
                ]}
                state={
                  status === "needsAttention" ? (
                    <Badge tone="warning" icon={<TriangleAlert aria-hidden />}>
                      {queueStatusLabel(t, status)}
                    </Badge>
                  ) : undefined
                }
              />
            </Group>
            {attention > 0 ? <QueueErrors queue={queue} /> : null}
          </div>
        );
      })}
    </div>
  );
}

function QueueErrors({ queue }: { queue: QueueSummaryDTO }) {
  const { t } = useI18n();
  const showMessage = useMessage();
  const [copied, setCopied] = useState<number | null>(null);
  const kinds = getKindLabels(t);
  const states = getErrorStateLabels(t);
  const samples = queue.error_samples ?? [];
  const runtime = formatDuration(queue.average_runtime_ms);
  const latency = formatDuration(queue.average_latency_ms);

  const copySample = async (sample: QueueErrorSampleDTO) => {
    try {
      await copyText(buildDiagnosticText(queue.name ?? "", sample));
      setCopied(sample.job_id ?? null);
      window.setTimeout(
        () => setCopied((current) => (current === sample.job_id ? null : current)),
        1600,
      );
    } catch {
      showMessage("error", t("common.copyFailed", "Copy failed."));
    }
  };

  return (
    <Disclosure
      title={t("monitor.diagnostics.review", "Review {{count}} errors", {
        count: queue.attention_jobs ?? 0,
      })}
    >
      <div className="flex flex-col gap-3 pt-2">
        <DefinitionList
          labelWidth={160}
          items={[
            { label: t("monitor.diagnostics.averageRuntime", "Average work time"), value: runtime },
            { label: t("monitor.diagnostics.averageLatency", "Average wait"), value: latency },
          ]}
        />
        {samples.length === 0 ? (
          <p className="text-body text-fg-muted">
            {t("monitor.diagnostics.noSamples", "No recent error details were recorded.")}
          </p>
        ) : (
          <ul className="flex flex-col rounded-lg border border-border">
            {samples.map((sample) => (
              <li
                key={sample.job_id}
                className="flex flex-col gap-1.5 border-t border-border px-3.5 py-3 first:border-t-0"
              >
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-body font-medium">
                    {kinds[sample.kind ?? ""] ?? unknownKindLabel(t, sample.kind)}
                  </span>
                  <Badge tone="warning">
                    {states[sample.state ?? ""] ??
                      t("monitor.queueSummary.errorStates.unknown", "Failed")}
                  </Badge>
                  <span className="ml-auto text-caption text-fg-muted">
                    <Timestamp
                      value={sample.attempted_at ?? sample.finalized_at ?? sample.created_at}
                    />
                  </span>
                </div>
                <p className="text-caption text-fg-muted">
                  {t("monitor.diagnostics.attempt", "Attempt {{current}} of {{max}}", {
                    current: sample.attempt ?? 0,
                    max: sample.max_attempts ?? 0,
                  })}
                </p>
                <p className="font-mono text-mono break-words whitespace-pre-wrap">
                  {sample.last_error ||
                    t("monitor.diagnostics.noMessage", "No error message was recorded.")}
                </p>
                <div>
                  <Button
                    size="sm"
                    variant="ghost"
                    leadingIcon={<Copy aria-hidden />}
                    onClick={() => void copySample(sample)}
                  >
                    {copied === sample.job_id
                      ? t("monitor.diagnostics.copied", "Copied")
                      : t("monitor.diagnostics.copy", "Copy error")}
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        )}
      </div>
    </Disclosure>
  );
}
