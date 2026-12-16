// `/lumen`, web/'s Lumen Intelligence (monitor/flows/lumen): the map of
// meaning with the facts that exist today in its docked panel. The Server
// serves no map layers yet (web/'s useLumenMap is always "unavailable"), so
// the map says so, the subject search and the subject commands are disabled,
// and web/'s map engine is not ported. The panel is web/'s LumenSummaryPanel:
// nodes needing attention, what each capability has understood with Reindex,
// and the nodes. The foot's sentence is lumenStatus's.
import { cleanup, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, Heading, Icon, Spinner } from "lumilio-ui";
import { Checkbox, Progress } from "lumilio-ui/controls";
import { Dialog } from "lumilio-ui/overlays";
import { useBreadcrumbs } from "../../../lib/breadcrumbs";
import { tn } from "../../../lib/i18n";
import { localizeAPIProblem } from "../../../lib/problem";
import { toast } from "../../../lib/toast";
import { loadCoverage, loadNodes, rebuildIndexes } from "./facts";
import { lumenStatus } from "./lumenStatus";
import type { LumenCapability, LumenCoverage, LumenFacts, LumenNodeFact } from "./types";

/** The registered names of the Lumen capabilities (web/'s capabilityLabels). */
export const capabilityLabel: Record<LumenCapability, () => string> = {
  semantic: () => t("settings.aiSettings.taskNames.semantic"),
  video_semantic: () => t("settings.aiSettings.taskNames.videoSemantic"),
  face: () => t("settings.aiSettings.taskNames.face"),
  ocr: () => t("settings.aiSettings.taskNames.ocr"),
  bioclip: () => t("settings.aiSettings.taskNames.bioclip"),
};
/** Reindex applies to these; BioCLIP is rebuilt with the album it feeds. */
const reindexable = new Set<LumenCapability>(["semantic", "video_semantic", "face", "ocr"]);
/** What the rebuild endpoint calls each capability. */
const TASK_OF: Record<LumenCapability, string | null> = { semantic: "semantic", video_semantic: "video_semantic", face: "face", ocr: "ocr", bioclip: null };

const STATE_LABELS: Record<string, () => string> = {
  connecting: () => t("monitor.capabilities.states.connecting"),
  unavailable: () => t("monitor.capabilities.states.unavailable"),
  pending: () => t("monitor.capabilities.states.pending"),
  incompatible: () => t("monitor.capabilities.states.incompatible"),
  active: () => t("monitor.capabilities.states.active"),
};
const stateLabel = (state: string) => (STATE_LABELS[state] ?? (() => t("monitor.capabilities.states.unknown")))();
const errorLabel = (code: string) => code.replaceAll("_", " ");

function statusSentence(facts: LumenFacts): { text: string; tone: string } {
  const status = lumenStatus(facts);
  switch (status.kind) {
    case "loading":
      return { text: t("monitor.lumen.status.loading"), tone: status.tone };
    case "error":
      return { text: t("monitor.lumen.status.error"), tone: status.tone };
    case "allUnderstood":
      return { text: tn("monitor.lumen.status.allUnderstood", status.total), tone: status.tone };
    case "noNode":
      return { text: t("monitor.lumen.status.noNode"), tone: status.tone };
    case "empty":
      return { text: t("monitor.lumen.status.empty"), tone: status.tone };
    case "noSemantic":
      return { text: t("monitor.lumen.status.noSemantic"), tone: status.tone };
    case "reading":
      return { text: tn("monitor.lumen.status.reading", status.total, { understood: status.understood }), tone: status.tone };
    case "progress":
      return { text: tn("monitor.lumen.status.progress", status.total, { understood: status.understood }), tone: status.tone };
  }
}

function CoverageRow(props: { coverage: LumenCoverage; noNodeProvides: boolean; disabled: boolean; onReindex: (capability: LumenCapability) => void }) {
  const label = capabilityLabel[props.coverage.capability]();
  const empty = props.coverage.total === 0;
  return (
    <View class="gap-1.5 border-b border-border py-3">
      <Text class="text-sm font-medium text-fg">{label}</Text>
      <Progress label={label} value={props.coverage.understood / Math.max(props.coverage.total, 1)} />
      <View class="min-h-7 flex-row flex-wrap items-center justify-between gap-x-2">
        <Text class="text-xs text-fg-muted">{empty ? "—" : t("monitor.lumen.coverage.numbers", { understood: props.coverage.understood, total: props.coverage.total })}</Text>
        {reindexable.has(props.coverage.capability) && !empty ? (
          <View accessibilityLabel={t("monitor.lumen.coverage.reindexNamed", { capability: label })} role="button" disabled={props.disabled} onPress={() => props.onReindex(props.coverage.capability)} class="flex-row items-center gap-1 rounded-md px-2 py-1">
            <Icon name="lucide/refresh-ccw" size={14} />
            <Text class="text-xs font-medium text-fg">{t("monitor.lumen.coverage.reindex")}</Text>
          </View>
        ) : null}
      </View>
      {props.noNodeProvides && !empty ? <Text class="text-xs text-fg-muted">{t("monitor.lumen.coverage.noNode")}</Text> : null}
    </View>
  );
}

function NodeRow(props: { node: LumenNodeFact }) {
  return (
    <View class="flex-row items-baseline justify-between gap-3 border-b border-border py-2.5">
      <Text class="min-w-0 flex-1 text-sm font-medium text-fg">{props.node.id}</Text>
      <Text class="text-xs text-fg-muted">{props.node.verdict !== "active" ? stateLabel(props.node.verdict) : props.node.ratePerMinute === null ? "—" : t("monitor.lumen.nodes.rate", { value: props.node.ratePerMinute })}</Text>
    </View>
  );
}

function ReindexDialog(props: { capability: LumenCapability; coverage: LumenCoverage | undefined; queuedJobs: number; onClose: () => void }) {
  const everything = signal(false);
  const pending = signal(false);
  const failure = signal("");
  const total = props.coverage?.total ?? 0;
  const missing = Math.max(total - (props.coverage?.understood ?? 0), 0);
  const label = capabilityLabel[props.capability]();
  async function confirm() {
    const task = TASK_OF[props.capability];
    if (!task) return;
    pending.set(true);
    failure.set("");
    try {
      const disabled = await rebuildIndexes(task, !everything());
      props.onClose();
      if (disabled.length > 0) {
        const names = disabled.map((key) => {
          const found = (Object.keys(TASK_OF) as LumenCapability[]).find((capability) => TASK_OF[capability] === key);
          return found ? capabilityLabel[found]() : key;
        });
        toast(t("monitor.lumen.reindex.disabled", { names: names.join(", ") }));
      }
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("monitor.lumen.reindex.failed")));
    } finally {
      pending.set(false);
    }
  }
  return (
    <Dialog
      open
      title={t("monitor.lumen.reindex.title", { capability: label })}
      description={everything() ? tn("monitor.lumen.reindex.all", total) : tn("monitor.lumen.reindex.missing", missing)}
      onClose={() => (pending() ? undefined : props.onClose())}
      footer={[
        <Button variant="ghost" label={t("common.cancel")} disabled={pending()} onPress={props.onClose} />,
        <Button variant="primary" label={t("monitor.lumen.reindex.confirm")} disabled={pending()} onPress={() => void confirm()} />,
      ]}
    >
      <View class="gap-3">
        {props.queuedJobs > 0 ? <Alert tone="warning">{tn("monitor.lumen.reindex.queued", props.queuedJobs)}</Alert> : null}
        <Checkbox label={t("monitor.lumen.reindex.everything")} checked={everything()} disabled={pending()} onChange={everything.set} />
        {failure() ? <Alert tone="danger">{failure()}</Alert> : null}
      </View>
    </Dialog>
  );
}

export function LumenPage() {
  useBreadcrumbs(() => [{ label: t("shell.nav.lumen") }]);
  const facts = signal<LumenFacts>({ coverage: { status: "loading", items: [], reindexJobs: 0 }, nodes: { status: "loading", items: [], discoveryDegraded: false } });
  const reindexing = signal<LumenCapability | null>(null);
  // A failed read keeps the last facts it had; only a first failure is an error.
  const readCoverage = () =>
    void loadCoverage().then(
      (coverage) => facts.set({ ...facts(), coverage: { status: "ready", ...coverage } }),
      () => (facts().coverage.status === "ready" ? undefined : facts.set({ ...facts(), coverage: { ...facts().coverage, status: "error" } })),
    );
  const readNodes = () =>
    void loadNodes().then(
      (nodes) => facts.set({ ...facts(), nodes: { status: "ready", ...nodes } }),
      () => (facts().nodes.status === "ready" ? undefined : facts.set({ ...facts(), nodes: { ...facts().nodes, status: "error" } })),
    );
  readCoverage();
  readNodes();
  const coverageTimer = setInterval(readCoverage, 15_000);
  const nodesTimer = setInterval(readNodes, 5_000);
  cleanup(() => {
    clearInterval(coverageTimer);
    clearInterval(nodesTimer);
  });

  const sentence = () => statusSentence(facts());
  const attention = () => facts().nodes.items.filter((node) => node.verdict === "unavailable" || node.verdict === "incompatible");
  const active = () => new Set(facts().nodes.items.filter((node) => node.verdict === "active").flatMap((node) => node.capabilities));
  const rows = () => facts().coverage.items.filter((item) => item.capability !== "video_semantic" || item.total > 0);
  const showMapNote = () => facts().coverage.status !== "loading" && facts().coverage.status !== "error";

  return (
    <View class="flex-1 flex-row overflow-hidden rounded-lg border border-border">
      <View class="flex-1 gap-3 bg-bg-sunken p-4">
        <View class="flex-row items-center gap-3">
          <Heading level={1}>{t("shell.nav.lumen")}</Heading>
          <View class="w-64">
            <Field label={t("monitor.lumen.search.label")} placeholder={t("monitor.lumen.search.placeholder")} disabled value="" onChange={() => undefined} />
          </View>
        </View>
        <View role="image" accessibilityLabel={t("monitor.lumen.map.labelUnavailable")} class="flex-1" />
        <View testID="lumen-status" class="gap-0.5 self-start rounded-md bg-bg-raised px-2 py-1">
          <Text class={`text-sm ${sentence().tone === "attention" ? "text-fg" : "text-fg-muted"}`}>{sentence().text}</Text>
          {showMapNote() ? <Text class="text-xs text-fg-subtle">{t("monitor.lumen.status.mapUnavailable")}</Text> : null}
        </View>
      </View>
      <View web={{ element: "aside" }} accessibilityLabel={t("monitor.lumen.panel.label")} class="w-60 border-l border-border px-4 pt-4">
        {attention().length > 0 || facts().nodes.discoveryDegraded ? (
          <View class="gap-2 border-b border-border pb-4">
            <Text class="text-xs font-medium text-fg-muted">{t("ledger.attention.label")}</Text>
            {attention().map((node) => (
              <View class="flex-row items-start gap-2">
                <Icon name="lucide/triangle-alert" size={16} />
                <View class="min-w-0 flex-1">
                  <Text class="text-sm text-fg">{node.verdict === "incompatible" ? t("monitor.lumen.attention.incompatible", { node: node.id }) : t("monitor.lumen.attention.unavailable", { node: node.id })}</Text>
                  {node.errorCode ? <Text class="text-xs text-fg-muted">{errorLabel(node.errorCode)}</Text> : null}
                </View>
              </View>
            ))}
            {facts().nodes.discoveryDegraded ? <Text class="text-sm text-fg">{t("monitor.capabilities.discovery.degraded")}</Text> : null}
          </View>
        ) : null}
        <View web={{ element: "section" }} accessibilityLabel={t("monitor.lumen.coverage.label")}>
          <Text class="pb-1 pt-1 text-xs font-medium text-fg-muted">{t("monitor.lumen.coverage.label")}</Text>
          {facts().coverage.status === "loading" ? (
            <Spinner label={t("common.loading")} />
          ) : facts().coverage.status === "error" ? (
            <Alert tone="warning">{t("monitor.lumen.coverage.error")}</Alert>
          ) : (
            rows().map((coverage) => (
              <CoverageRow
                coverage={coverage}
                noNodeProvides={facts().nodes.status === "ready" && active().size > 0 && !active().has(coverage.capability)}
                disabled={reindexing() !== null}
                onReindex={reindexing.set}
              />
            ))
          )}
        </View>
        <View web={{ element: "section" }} accessibilityLabel={t("monitor.lumen.nodes.label")} class="pt-4">
          <Text class="pb-1 text-xs font-medium text-fg-muted">{t("monitor.lumen.nodes.label")}</Text>
          {facts().nodes.status === "loading" ? (
            <Spinner label={t("common.loading")} />
          ) : facts().nodes.status === "error" ? (
            <Text class="py-2 text-xs text-fg-muted">{t("monitor.lumen.nodes.error")}</Text>
          ) : facts().nodes.items.length === 0 ? (
            <Text class="py-2 text-xs text-fg-muted">{t("monitor.lumen.nodes.none")}</Text>
          ) : (
            facts().nodes.items.map((node) => <NodeRow node={node} />)
          )}
        </View>
        <View class="gap-2 pt-4">
          <Text class="text-xs font-medium text-fg-muted">{t("monitor.lumen.subject.label")}</Text>
          <View class="flex-row gap-2">
            <Button size="sm" label={t("monitor.lumen.subject.rename")} disabled onPress={() => undefined} />
            <Button size="sm" label={t("monitor.lumen.subject.hide")} disabled onPress={() => undefined} />
          </View>
          <Text class="text-xs text-fg-muted">{t("monitor.lumen.subject.unavailable")}</Text>
        </View>
      </View>
      {reindexing() ? (
        <ReindexDialog
          capability={reindexing()!}
          coverage={facts().coverage.items.find((item) => item.capability === reindexing())}
          queuedJobs={facts().coverage.reindexJobs}
          onClose={() => {
            reindexing.set(null);
            void loadCoverage().then((coverage) => facts.set({ ...facts(), coverage: { status: "ready", ...coverage } }), () => null);
          }}
        />
      ) : null}
    </View>
  );
}
