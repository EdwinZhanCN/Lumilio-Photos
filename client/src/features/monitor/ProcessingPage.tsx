// Settings, Processing (mirrors web/src/features/monitor/flows/processing/):
// a status LedgerPage, read every 5 s while it is open. The StatusSentence
// says whether anything needs the person, with when it was checked; the
// AttentionGroup exists only while a stage has failed files (each FailedStage
// with Retry all and its failed files) or files wait for a Lumi node; the Pipeline is web/'s PipelineTable
// of each stage's waiting, running and failed work and its last activity, under
// CollectionState's loading, empty and error states. Diagnostics opens the
// background queues.
import { computed, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Badge, Button, Skeleton } from "lumilio-ui";
import { LedgerPage, PageHeader, Section } from "../../components/page";
import { CollectionState, EmptyState, type CollectionStatus } from "../../components/collection";
import { AttentionGroup, formatRelativeTime, Row, StatusSentence, Timestamp } from "../../components/ledger";
import { Table, TableBody, TableCell, TableHead, TableHeaderCell, TableRow } from "lumilio-ui/controls";
import { tn } from "../../lib/i18n";
import { effectiveLanguage } from "../../lib/preferences";
import { api } from "../../lib/session";
import { DiagnosticsDialog } from "./DiagnosticsDialog";
import { FailedStage } from "./FailedStage";
import { poll } from "./poll";
import { processingFacts, processingSentence, processingTone, stageCount, stageLabel, unitLabel, type ProcessingStage, type ProcessingSummary } from "./processing";

export function ProcessingPage(props: { navigate: (path: string) => void }) {
  const summary = signal<ProcessingSummary | null>(null);
  const failed = signal(false);
  const checkedAt = signal<Date | null>(null);
  // web/'s `pending={query.isFetching}`: the first read is already under way.
  const fetching = signal(true);
  const diagnosticsOpen = signal(false);
  let latest = 0;
  // Only the latest read counts; a read that fails keeps the last summary.
  const read = async (initial = false) => {
    const own = ++latest;
    if (!initial) fetching.set(true);
    try {
      const { data } = await api.GET("/api/v1/admin/processing", {});
      if (own !== latest) return;
      if (!data) {
        failed.set(true);
        return;
      }
      summary.set(data as ProcessingSummary);
      const generated = new Date((data as { generated_at?: string }).generated_at ?? Date.now());
      checkedAt.set(Number.isNaN(generated.getTime()) ? new Date() : generated);
      failed.set(false);
    } catch {
      if (own === latest) failed.set(true);
    } finally {
      if (own === latest) fetching.set(false);
    }
  };
  let first = true;
  poll(5000, () => {
    const initial = first;
    first = false;
    return read(initial);
  });
  const refresh = () => void read();

  const stages = computed(() => summary()?.stages ?? []);
  const awaitingLumi = computed(() => (summary() ? processingFacts(summary()!).awaitingLumi : 0));
  const failedStages = computed(() => stages().filter((stage) => (stage.failed ?? 0) > 0));
  const collection = computed<CollectionStatus>(() => (summary() ? (stages().length > 0 ? "ready" : "empty") : failed() ? "error" : "loading"));
  const status = () => (
    <If
      when={summary()}
      else={
        <If when={failed()} else={<Skeleton width={256} height={20} />}>
          <StatusSentence tone="attention">{t("monitor.processing.unreadable")}</StatusSentence>
        </If>
      }
    >
      {(current) => (
        <StatusSentence
          tone={processingTone(processingFacts(current()))}
          caption={checkedAt() ? t("monitor.processing.checked", { time: formatRelativeTime(checkedAt()!, effectiveLanguage()) }) : undefined}
        >
          {processingSentence(processingFacts(current()))}
        </StatusSentence>
      )}
    </If>
  );
  const number = (value: number) => new Intl.NumberFormat(effectiveLanguage()).format(value);
  // The table's own width (web/'s container queries for the columns it drops).
  const tableWidth = signal(1024);
  const stageState = (stage: ProcessingStage) =>
    (stage.failed ?? 0) > 0 ? (
      <Badge tone="warning" icon="lucide/triangle-alert">
        {t("monitor.processing.state.failing")}
      </Badge>
    ) : (stage.retrying ?? 0) > 0 ? (
      <Badge tone="warning" icon="lucide/rotate-cw">
        {t("monitor.processing.state.retrying", { what: stageCount(stage.unit, stage.retrying ?? 0) })}
      </Badge>
    ) : null;
  return (
    <>
      <LedgerPage
        kind="status"
        header={
          <PageHeader
            title={t("monitor.processing.title")}
            actions={
              <>
                <Button variant="ghost" leadingIcon="lucide/refresh-cw" label={t("monitor.processing.refresh")} pending={fetching()} onPress={refresh} />
                <Button leadingIcon="lucide/stethoscope" label={t("monitor.processing.diagnostics.title")} onPress={() => diagnosticsOpen.set(true)} />
              </>
            }
          />
        }
        status={status()}
        attention={
          <AttentionGroup show={failedStages().length > 0 || awaitingLumi() > 0} label={t("monitor.processing.attention.label")} description={t("monitor.processing.attention.description")}>
            <Each of={failedStages()} key={(stage) => stage.id}>
              {(stage) => <FailedStage stage={stage()} onChanged={refresh} />}
            </Each>
            <If when={awaitingLumi() > 0}>
              <Row
                icon="lumen"
                name={tn("monitor.processing.awaitingLumi.name", awaitingLumi())}
                description={t("monitor.processing.awaitingLumi.description")}
                action={<Button size="sm" label={t("monitor.processing.awaitingLumi.open")} onPress={() => props.navigate("/settings/ai")} />}
              />
            </If>
          </AttentionGroup>
        }
      >
        <Section label={t("monitor.processing.pipeline.label")} description={t("monitor.processing.pipeline.description")}>
          <View class="gap-3">
            <If when={failed() && summary()}>
              <Alert tone="warning">{t("monitor.processing.stale")}</Alert>
            </If>
            <CollectionState
              status={collection()}
              empty={<EmptyState title={t("monitor.processing.empty.title")} sentence={t("monitor.processing.empty.sentence")} />}
              error={{ message: t("monitor.processing.unreadable"), onRetry: refresh }}
            >
              {/* web/'s PipelineTable: the state badge follows the stage's name in
                  its cell (it never moves the counts), the unit is the caption
                  under it, and a narrow table drops Running, then Last activity,
                  rather than scroll sideways. */}
              <View onLayout={(e) => tableWidth.set(e.bounds.size.width)}>
                <Table label={t("monitor.processing.pipeline.label")}>
                  <TableHead>
                    <TableRow header>
                      <TableHeaderCell>{t("monitor.processing.pipeline.stage")}</TableHeaderCell>
                      <TableHeaderCell align="right" width={88}>
                        {t("monitor.processing.pipeline.waiting")}
                      </TableHeaderCell>
                      <If when={tableWidth() >= 384}>
                        <TableHeaderCell align="right" width={88}>
                          {t("monitor.processing.pipeline.running")}
                        </TableHeaderCell>
                      </If>
                      <TableHeaderCell align="right" width={88}>
                        {t("monitor.processing.pipeline.failed")}
                      </TableHeaderCell>
                      <If when={tableWidth() >= 480}>
                        <TableHeaderCell width={120}>{t("monitor.processing.pipeline.lastActivity")}</TableHeaderCell>
                      </If>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    <Each of={stages()} key={(stage) => stage.id}>
                      {(stage) => (
                        <TableRow>
                          <TableCell>
                            <View testID={`stage-${stage().id}`} class="min-w-0 max-w-full">
                              <View class="flex-row flex-wrap items-center gap-x-2 gap-y-0.5">
                                <Text class="text-sm font-medium text-fg">{stageLabel(stage().id)}</Text>
                                {stageState(stage())}
                              </View>
                              <Text class="text-xs text-fg-muted">{unitLabel(stage().unit)}</Text>
                            </View>
                          </TableCell>
                          <TableCell width={88} numeric zero={(stage().queued ?? 0) === 0}>
                            {number(stage().queued ?? 0)}
                          </TableCell>
                          <If when={tableWidth() >= 384}>
                            <TableCell width={88} numeric zero={(stage().running ?? 0) === 0}>
                              {number(stage().running ?? 0)}
                            </TableCell>
                          </If>
                          <TableCell width={88} numeric zero={(stage().failed ?? 0) === 0}>
                            {number(stage().failed ?? 0)}
                          </TableCell>
                          <If when={tableWidth() >= 480}>
                            <TableCell width={120} muted>
                              <Timestamp value={stage().last_activity_at} />
                            </TableCell>
                          </If>
                        </TableRow>
                      )}
                    </Each>
                  </TableBody>
                </Table>
              </View>
            </CollectionState>
          </View>
        </Section>
      </LedgerPage>
      <If when={diagnosticsOpen()}>
        <DiagnosticsDialog onClose={() => diagnosticsOpen.set(false)} />
      </If>
    </>
  );
}
