// web/'s Diagnostics dialog and QueueList: the background queues' delivery
// totals (not file progress), then each queue: what it is, what remains, its
// errors and latest activity. A queue with errors lists its recent samples
// (kind, state, attempt, message) with Copy error, which copies the operator's
// diagnostic text.
import { Clipboard, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Badge, Button } from "lumilio-ui";
import { Dialog } from "lumilio-ui/overlays";
import { tn } from "../../lib/i18n";
import { effectiveLanguage } from "../../lib/preferences";
import { api } from "../../lib/session";
import { toast } from "../../lib/toast";
import { buildDiagnosticText, errorStateLabel, formatDuration, kindLabel, queueCopy, queueStatus, type QueueErrorSample, type QueueSummary } from "./queues";

type Diagnostics = { available?: number; scheduled?: number; running?: number; retryable?: number; completed?: number; discarded?: number; cancelled?: number; queues?: QueueSummary[] };
const when = (value?: string) => (value ? new Intl.DateTimeFormat(effectiveLanguage(), { dateStyle: "medium", timeStyle: "short" }).format(new Date(value)) : "—");

function QueueErrors(props: { queue: QueueSummary }) {
  const open = signal(false);
  const copied = signal<number | null>(null);
  const samples = () => props.queue.error_samples ?? [];
  async function copy(sample: QueueErrorSample) {
    try {
      await Clipboard.writeText(buildDiagnosticText(props.queue.name ?? "", sample));
      copied.set(sample.job_id ?? null);
      setTimeout(() => copied() === sample.job_id && copied.set(null), 1600);
    } catch {
      toast(t("common.copyFailed"), { tone: "danger" });
    }
  }
  return (
    <View class="gap-2 pl-4">
      <Button size="sm" variant="ghost" leadingIcon={open() ? "lucide/chevron-down" : "lucide/chevron-right"} label={tn("monitor.diagnostics.review", props.queue.attention_jobs ?? 0)} onPress={() => open.set(!open())} />
      {open() ? (
        <View class="gap-3">
          <Text class="text-xs text-fg-muted">{`${t("monitor.diagnostics.averageRuntime")}: ${formatDuration(props.queue.average_runtime_ms) ?? "—"} · ${t("monitor.diagnostics.averageLatency")}: ${formatDuration(props.queue.average_latency_ms) ?? "—"}`}</Text>
          {samples().length === 0 ? (
            <Text class="text-sm text-fg-muted">{t("monitor.diagnostics.noSamples")}</Text>
          ) : (
            <View web={{ element: "ul" }} class="rounded-lg border border-border">
              {samples().map((sample) => (
                <View web={{ element: "li" }} class="gap-1.5 border-t border-border px-3.5 py-3">
                  <View class="flex-row flex-wrap items-center gap-2">
                    <Text class="text-sm font-medium text-fg">{kindLabel(sample.kind)}</Text>
                    <Badge tone="warning">{errorStateLabel(sample.state)}</Badge>
                    <Text class="ml-auto text-xs text-fg-muted">{when(sample.attempted_at ?? sample.finalized_at ?? sample.created_at)}</Text>
                  </View>
                  <Text class="text-xs text-fg-muted">{t("monitor.diagnostics.attempt", { current: sample.attempt ?? 0, max: sample.max_attempts ?? 0 })}</Text>
                  <View selectable>
                    <Text class="font-mono text-xs text-fg">{sample.last_error || t("monitor.diagnostics.noMessage")}</Text>
                  </View>
                  <View class="flex-row">
                    <Button size="sm" variant="ghost" leadingIcon="lucide/copy" label={copied() === sample.job_id ? t("monitor.diagnostics.copied") : t("monitor.diagnostics.copy")} onPress={() => void copy(sample)} />
                  </View>
                </View>
              ))}
            </View>
          )}
        </View>
      ) : null}
    </View>
  );
}

export function DiagnosticsDialog(props: { onClose: () => void }) {
  const data = signal<Diagnostics | null>(null);
  const failed = signal(false);
  void api.GET("/api/v1/admin/processing/diagnostics", {}).then(
    ({ data: body }) => (body ? data.set(body as Diagnostics) : failed.set(true)),
    () => failed.set(true),
  );
  const number = (value: number) => new Intl.NumberFormat(effectiveLanguage()).format(value);
  const d = () => data()!;
  return (
    <Dialog open title={t("monitor.processing.diagnostics.title")} description={t("monitor.diagnostics.description")} onClose={props.onClose} footer={<Button variant="ghost" label={t("common.close")} onPress={props.onClose} />}>
      {failed() ? (
        <Alert tone="warning">{t("monitor.diagnostics.failed")}</Alert>
      ) : data() === null ? (
        <Text class="text-sm text-fg-muted">{t("common.loading")}</Text>
      ) : (
        <View class="gap-5">
          <View web={{ element: "ul" }} accessibilityLabel={t("monitor.processing.diagnostics.title")} class="flex-row flex-wrap gap-4">
            {[
              [t("monitor.delivery.active"), (d().available ?? 0) + (d().scheduled ?? 0) + (d().running ?? 0) + (d().retryable ?? 0)],
              [t("monitor.delivery.completed"), d().completed ?? 0],
              [t("monitor.delivery.discarded"), d().discarded ?? 0],
              [t("monitor.delivery.cancelled"), d().cancelled ?? 0],
            ].map(([label, value]) => (
              <View web={{ element: "li" }} class="gap-0.5">
                <Text class="text-xs text-fg-muted">{label as string}</Text>
                <Text class="font-mono text-sm text-fg">{number(value as number)}</Text>
              </View>
            ))}
          </View>
          {(d().queues ?? []).length === 0 ? (
            <Text class="text-sm text-fg-muted">{t("monitor.diagnostics.noQueues")}</Text>
          ) : (
            <View role="table" accessibilityLabel={t("monitor.diagnostics.queue")} class="gap-2">
              <View role="row" class="flex-row gap-3 px-1">
                <View role="columnheader" class="flex-1"><Text class="text-xs text-fg-subtle">{t("monitor.diagnostics.queue")}</Text></View>
                <View role="columnheader" class="w-20 items-end"><Text class="text-xs text-fg-subtle">{t("monitor.diagnostics.remaining")}</Text></View>
                <View role="columnheader" class="w-16 items-end"><Text class="text-xs text-fg-subtle">{t("monitor.diagnostics.attention")}</Text></View>
                <View role="columnheader" class="w-32"><Text class="text-xs text-fg-subtle">{t("monitor.diagnostics.latest")}</Text></View>
              </View>
              {(d().queues ?? []).map((queue) => {
                const known = queueCopy(queue.name ?? "");
                return (
                  <View class="gap-1">
                    <View role="row" class="flex-row items-center gap-3 border-t border-border px-1 py-2">
                      <View role="cell" class="min-w-0 flex-1">
                        <View class="flex-row items-center gap-2">
                          <Text class="text-sm font-medium text-fg">{known?.name ?? t("monitor.diagnostics.otherQueue")}</Text>
                          {queueStatus(queue) === "needsAttention" ? <Badge tone="warning">{t("monitor.queueSummary.status.needsAttention")}</Badge> : null}
                        </View>
                        <Text class={known ? "text-xs text-fg-muted" : "font-mono text-xs text-fg-muted"}>{known?.description ?? queue.name ?? ""}</Text>
                      </View>
                      <View role="cell" class="w-20 items-end"><Text class="font-mono text-sm text-fg">{number(queue.remaining_jobs ?? 0)}</Text></View>
                      <View role="cell" class="w-16 items-end"><Text class="font-mono text-sm text-fg">{number(queue.attention_jobs ?? 0)}</Text></View>
                      <View role="cell" class="w-32"><Text class="text-xs text-fg-muted">{when(queue.latest_activity_at)}</Text></View>
                    </View>
                    {(queue.attention_jobs ?? 0) > 0 ? <QueueErrors queue={queue} /> : null}
                  </View>
                );
              })}
            </View>
          )}
        </View>
      )}
    </Dialog>
  );
}
