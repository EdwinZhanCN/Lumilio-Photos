// web/'s Processing page: the status sentence, the stages that
// need attention (each failing stage with Retry all and its failed files:
// FailedStage), and the pipeline: each stage's waiting, running and failed
// work and its last activity. Diagnostics opens the background queues.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Badge, Button, Heading, Spinner } from "lumilio-ui";
import { effectiveLanguage } from "../../lib/preferences";
import { api } from "../../lib/session";
import { DiagnosticsDialog } from "./DiagnosticsDialog";
import { FailedStage } from "./FailedStage";
import { processingFacts, processingSentence, stageCount, stageLabel, type ProcessingStage, type ProcessingSummary } from "./processing";

const when = (value?: string) => (value ? new Intl.DateTimeFormat(effectiveLanguage(), { dateStyle: "medium", timeStyle: "short" }).format(new Date(value)) : "—");

export function ProcessingPage() {
  const summary = signal<ProcessingSummary | null>(null);
  const failed = signal(false);
  const diagnosticsOpen = signal(false);
  const load = () =>
    void api.GET("/api/v1/admin/processing", {}).then(
      ({ data }) => (data ? (summary.set(data as ProcessingSummary), failed.set(false)) : failed.set(true)),
      () => failed.set(true),
    );
  load();
  const stages = () => ((summary() as { stages?: ProcessingStage[] } | null)?.stages ?? []) as ProcessingStage[];
  return (
    <View class="gap-6">
      <View class="flex-row items-center gap-2">
        <View class="flex-1">
          <Heading level={1}>{t("monitor.processing.title")}</Heading>
        </View>
        <Button size="sm" variant="ghost" leadingIcon="lucide/refresh-cw" label={t("monitor.processing.refresh")} onPress={load} />
        <Button size="sm" variant="ghost" leadingIcon="processing" label={t("monitor.processing.diagnostics.title")} onPress={() => diagnosticsOpen.set(true)} />
      </View>
      {summary() ? (
        <Text class="text-sm text-fg">{processingSentence(processingFacts(summary()!))}</Text>
      ) : failed() ? (
        <Alert tone="warning">{t("monitor.processing.unreadable")}</Alert>
      ) : (
        <Spinner label={t("common.loading")} />
      )}
      {stages().some((stage) => (stage.failed ?? 0) > 0) ? (
        <View class="gap-2">
          <Heading level={2}>{t("monitor.processing.attention.label")}</Heading>
          <Text class="text-xs text-fg-muted">{t("monitor.processing.attention.description")}</Text>
          <View web={{ element: "ul" }} accessibilityLabel={t("monitor.processing.attention.label")}>
            {stages()
              .filter((stage) => (stage.failed ?? 0) > 0)
              .map((stage) => (
                <FailedStage stage={stage} onChanged={load} />
              ))}
          </View>
        </View>
      ) : null}
      {stages().length > 0 ? (
        <View class="gap-2">
          <Heading level={2}>{t("monitor.processing.pipeline.label")}</Heading>
          <Text class="text-xs text-fg-muted">{t("monitor.processing.pipeline.description")}</Text>
          <View role="table" accessibilityLabel={t("monitor.processing.pipeline.label")} class="overflow-hidden rounded-lg border border-border">
            <View role="row" class="flex-row items-center gap-4 bg-bg-sunken px-3.5 py-2">
              <View role="columnheader" class="min-w-0 flex-1"><Text class="text-xs text-fg-subtle">{t("monitor.processing.pipeline.stage")}</Text></View>
              <View role="columnheader" class="w-20 items-end"><Text class="text-xs text-fg-subtle">{t("monitor.processing.pipeline.waiting")}</Text></View>
              <View role="columnheader" class="w-20 items-end"><Text class="text-xs text-fg-subtle">{t("monitor.processing.pipeline.running")}</Text></View>
              <View role="columnheader" class="w-20 items-end"><Text class="text-xs text-fg-subtle">{t("monitor.processing.pipeline.failed")}</Text></View>
              <View role="columnheader" class="w-44"><Text class="text-xs text-fg-subtle">{t("monitor.processing.pipeline.lastActivity")}</Text></View>
            </View>
            {stages().map((stage) => (
              <View role="row" class="flex-row items-center gap-4 border-t border-border px-3.5 py-2">
                <View role="cell" class="min-w-0 flex-1 flex-row items-center gap-2">
                  <Text class="text-sm font-medium text-fg">{stageLabel(stage.id)}</Text>
                  {stage.status === "attention" ? <Badge>{t("monitor.processing.state.failing")}</Badge> : null}
                  {(stage.retrying ?? 0) > 0 ? <Badge>{t("monitor.processing.state.retrying", { what: stageCount(stage.unit, stage.retrying ?? 0) })}</Badge> : null}
                </View>
                <View role="cell" class="w-20 items-end"><Text class="text-sm text-fg">{String(stage.queued ?? 0)}</Text></View>
                <View role="cell" class="w-20 items-end"><Text class="text-sm text-fg">{String(stage.running ?? 0)}</Text></View>
                <View role="cell" class="w-20 items-end"><Text class={`text-sm ${(stage.failed ?? 0) > 0 ? "text-danger" : "text-fg"}`}>{String(stage.failed ?? 0)}</Text></View>
                <View role="cell" class="w-44"><Text class="text-sm text-fg-muted">{when(stage.last_activity_at)}</Text></View>
              </View>
            ))}
          </View>
        </View>
      ) : null}
      {diagnosticsOpen() ? <DiagnosticsDialog onClose={() => diagnosticsOpen.set(false)} /> : null}
    </View>
  );
}
