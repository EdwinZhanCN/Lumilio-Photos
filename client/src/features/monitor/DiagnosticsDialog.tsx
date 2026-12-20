// web/'s Diagnostics dialog and QueueList: the background queues' delivery
// totals (not file progress), read every 5 s while open, then each queue:
// what it is, what remains, its errors and latest activity. A queue with
// errors lists its recent samples (kind, state, attempt, message) with Copy
// error, which copies the operator's diagnostic text.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Badge, Button, Skeleton } from "lumilio-ui";
import { Disclosure } from "lumilio-ui/controls";
import { DefinitionList, Group, HairlineItem, HairlineList, Row, SpecStrip, Timestamp } from "../../components/ledger";
import { copyText } from "../../platform/clipboard";
import { Dialog } from "lumilio-ui/overlays";
import { tn } from "../../lib/i18n";
import { effectiveLanguage } from "../../lib/preferences";
import { api } from "../../lib/session";
import { toast } from "../../lib/toast";
import { poll } from "./poll";
import { buildDiagnosticText, errorStateLabel, formatDuration, kindLabel, queueCopy, queueStatus, type QueueErrorSample, type QueueSummary } from "./queues";

type Diagnostics = { available?: number; scheduled?: number; running?: number; retryable?: number; completed?: number; discarded?: number; cancelled?: number; queues?: QueueSummary[] };

/** web/'s QueueErrors: a disclosure with the queue's timings and its recent error samples. */
function QueueErrors(props: { queue: QueueSummary }) {
  const copied = signal<number | null>(null);
  const samples = () => props.queue.error_samples ?? [];
  async function copy(sample: QueueErrorSample) {
    if (await copyText(buildDiagnosticText(props.queue.name ?? "", sample)).catch(() => false)) {
      copied.set(sample.job_id ?? null);
      setTimeout(() => copied() === sample.job_id && copied.set(null), 1600);
    } else {
      toast(t("common.copyFailed"), { tone: "danger" });
    }
  }
  return (
    <Disclosure title={tn("monitor.diagnostics.review", props.queue.attention_jobs ?? 0)}>
      <View class="gap-3 pt-2">
        <DefinitionList
          labelWidth={160}
          items={[
            { label: t("monitor.diagnostics.averageRuntime"), value: formatDuration(props.queue.average_runtime_ms) },
            { label: t("monitor.diagnostics.averageLatency"), value: formatDuration(props.queue.average_latency_ms) },
          ]}
        />
        <If when={samples().length > 0} else={<Text class="text-sm text-fg-muted">{t("monitor.diagnostics.noSamples")}</Text>}>
          <HairlineList>
            <Each of={samples()} key={(sample) => String(sample.job_id)}>
              {(sample) => (
                <HairlineItem>
                  <View class="flex-row flex-wrap items-center gap-2">
                    <Text class="text-sm font-medium text-fg">{kindLabel(sample().kind)}</Text>
                    <Badge tone="warning">{errorStateLabel(sample().state)}</Badge>
                    <View class="ml-auto">
                      <Timestamp value={sample().attempted_at ?? sample().finalized_at ?? sample().created_at} size="caption" />
                    </View>
                  </View>
                  <Text class="text-xs text-fg-muted">{t("monitor.diagnostics.attempt", { current: sample().attempt ?? 0, max: sample().max_attempts ?? 0 })}</Text>
                  <View selectable>
                    <Text class="font-mono text-xs text-fg">{sample().last_error || t("monitor.diagnostics.noMessage")}</Text>
                  </View>
                  <View class="flex-row">
                    <Button
                      size="sm"
                      variant="ghost"
                      leadingIcon="lucide/copy"
                      label={copied() === sample().job_id ? t("monitor.diagnostics.copied") : t("monitor.diagnostics.copy")}
                      onPress={() => void copy(sample())}
                    />
                  </View>
                </HairlineItem>
              )}
            </Each>
          </HairlineList>
        </If>
      </View>
    </Disclosure>
  );
}

/** web/'s QueueList: one Ledger group per queue (what it is, what remains, its errors, its latest activity). */
function QueueList(props: { queues: QueueSummary[] }) {
  const number = (value: number) => new Intl.NumberFormat(effectiveLanguage()).format(value);
  return (
    <If when={props.queues.length > 0} else={<Text class="text-sm text-fg-muted">{t("monitor.diagnostics.noQueues")}</Text>}>
      <View class="gap-4">
        <Each of={props.queues} key={(queue) => queue.name ?? ""}>
          {(queue) => {
            const known = () => queueCopy(queue().name ?? "");
            const remaining = () => queue().remaining_jobs ?? 0;
            const attention = () => queue().attention_jobs ?? 0;
            return (
              <View class="gap-2">
                <Group
                  nameLabel={t("monitor.diagnostics.queue")}
                  columns={[
                    { label: t("monitor.diagnostics.remaining"), align: "right", width: 88 },
                    { label: t("monitor.diagnostics.attention"), align: "right", width: 72 },
                    { label: t("monitor.diagnostics.latest"), width: 120 },
                  ]}
                >
                  <Row
                    name={known()?.name ?? t("monitor.diagnostics.otherQueue")}
                    description={known()?.description}
                    mono={known() ? undefined : queue().name}
                    cells={[
                      <Text class={`tabular-nums text-sm ${remaining() === 0 ? "text-fg-faint" : "text-fg-muted"}`}>{number(remaining())}</Text>,
                      <Text class={`tabular-nums text-sm ${attention() === 0 ? "text-fg-faint" : "text-fg-muted"}`}>{number(attention())}</Text>,
                      <Timestamp value={queue().latest_activity_at} />,
                    ]}
                    state={
                      queueStatus(queue()) === "needsAttention" ? (
                        <Badge tone="warning" icon="lucide/triangle-alert">
                          {t("monitor.queueSummary.status.needsAttention")}
                        </Badge>
                      ) : undefined
                    }
                  />
                </Group>
                <If when={attention() > 0}>
                  <QueueErrors queue={queue()} />
                </If>
              </View>
            );
          }}
        </Each>
      </View>
    </If>
  );
}

/** River delivery records: execution attempts, never file progress. Read every 5 s while open. */
export function DiagnosticsDialog(props: { onClose: () => void }) {
  const data = signal<Diagnostics | null>(null);
  const failed = signal(false);
  // A read that fails keeps the last totals; it says so above the footer (web/'s `error`).
  poll(5000, () =>
    api.GET("/api/v1/admin/processing/diagnostics", { params: { query: { error_limit: 5 } } }).then(
      ({ data: body }) => {
        if (!body) return failed.set(true);
        data.set(body as Diagnostics);
        failed.set(false);
      },
      () => failed.set(true),
    ),
  );
  const number = (value: number) => new Intl.NumberFormat(effectiveLanguage()).format(value);
  const d = () => data()!;
  return (
    <Dialog
      open
      size="lg"
      title={t("monitor.processing.diagnostics.title")}
      description={t("monitor.diagnostics.description")}
      onClose={props.onClose}
      footer={<Button label={t("common.close")} onPress={props.onClose} />}
    >
      <If when={!failed() && data() === null}>
        <View accessibilityState={{ busy: true }} class="gap-2">
          <Skeleton height={40} />
          <Skeleton height={64} />
        </View>
      </If>
      <If when={data()}>
        <View class="gap-5">
          <SpecStrip
            items={[
              { label: t("monitor.delivery.active"), value: number((d().available ?? 0) + (d().scheduled ?? 0) + (d().running ?? 0) + (d().retryable ?? 0)) },
              { label: t("monitor.delivery.completed"), value: number(d().completed ?? 0) },
              { label: t("monitor.delivery.discarded"), value: number(d().discarded ?? 0) },
              { label: t("monitor.delivery.cancelled"), value: number(d().cancelled ?? 0) },
            ]}
          />
          <QueueList queues={d().queues ?? []} />
        </View>
      </If>
      <If when={failed()}>
        <Alert tone="warning">{t("monitor.diagnostics.failed")}</Alert>
      </If>
    </Dialog>
  );
}
