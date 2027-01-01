// `/lumen`, Lumi Intelligence: the map of meaning (map/MeaningMap), framed
// like a Group inside the page's inset. The one bar over it holds the title, a
// search of the subjects and the largest of them, which light their regions;
// the foot says how far Lumi has read. The panel holds what needs attention,
// what each capability has understood with Reindex, the nodes and the subject,
// or the asset chosen on the map; docked beside the map from 640 px, under it
// below.
import { computed, locale, signal, Text, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import { WorkbenchPage, SidePanel } from "../../../components/page";
import { StatusSentence } from "../../../components/ledger";
import { Alert, Button, Icon, LabelText, Pressable, SearchField, Skeleton } from "lumilio-ui";
import { motion } from "lumilio-ui/motion";
import { Checkbox, Progress } from "lumilio-ui/controls";
import { Dialog } from "lumilio-ui/overlays";
import { useBreadcrumbs } from "../../../lib/breadcrumbs";
import { tn } from "../../../lib/i18n";
import { localizeAPIProblem } from "../../../lib/problem";
import { toast } from "../../../lib/toast";
import { poll } from "../poll";
import { loadCoverage, loadNodes, rebuildIndexes } from "./facts";
import { lumenStatus } from "./lumenStatus";
import { AssetPanel, SubjectName, type Correct } from "./map/AssetPanel";
import { readAsset, readMeaningMap } from "./map/data";
import { MeaningMap } from "./map/MeaningMap";
import { around, readRegions, searchRegions, subjects, withInner, type Region } from "./map/regions";
import type { Box } from "./map/scene";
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

/** web/'s capabilityVocabulary stateLabel, for the verdicts a node can have. */
const STATE_LABELS: Record<string, () => string> = {
  connecting: () => t("monitor.capabilities.states.connecting"),
  unavailable: () => t("monitor.capabilities.states.unavailable"),
  pending: () => t("monitor.capabilities.states.pending"),
  incompatible: () => t("monitor.capabilities.states.incompatible"),
  active: () => t("monitor.capabilities.states.active"),
};
const stateLabel = (state: string) => (STATE_LABELS[state] ?? (() => t("monitor.capabilities.states.unknown")))();

/** web/'s errorCodeLabel: a typed discovery failure, or the raw code made readable. */
const ERROR_LABELS: Record<string, () => string> = {
  query_timed_out: () => t("monitor.capabilities.errors.queryTimedOut"),
  query_failed: () => t("monitor.capabilities.errors.queryFailed"),
  socket_open_failed: () => t("monitor.capabilities.errors.socketOpenFailed"),
  socket_send_failed: () => t("monitor.capabilities.errors.socketSendFailed"),
  socket_read_failed: () => t("monitor.capabilities.errors.socketReadFailed"),
  resolve_failed: () => t("monitor.capabilities.errors.resolveFailed"),
  watch_start_failed: () => t("monitor.capabilities.errors.watchStartFailed"),
  watch_closed: () => t("monitor.capabilities.errors.watchClosed"),
  transport_unavailable: () => t("monitor.capabilities.errors.transportUnavailable"),
  capability_rpc_unimplemented: () => t("monitor.capabilities.errors.capabilityUnimplemented"),
  protocol_incompatible: () => t("monitor.capabilities.errors.protocolIncompatible"),
  incompatible: () => t("monitor.capabilities.errors.incompatible"),
};
const errorCodeLabel = (code: string) => ERROR_LABELS[code]?.() ?? code.replaceAll("_", " ");

function statusSentence(facts: LumenFacts): { text: string; tone: "ok" | "busy" | "attention" } {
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

function CoverageRow(props: { coverage: LumenCoverage; busy: boolean; noNodeProvides: boolean; disabled: boolean; onReindex: (capability: LumenCapability) => void }) {
  const label = () => capabilityLabel[props.coverage.capability]();
  const empty = () => props.coverage.total === 0;
  return (
    <View class="gap-1.5 border-b border-border py-3">
      <Text class="text-sm font-medium text-fg">{label()}</Text>
      <Progress label={label()} value={props.coverage.understood} max={Math.max(props.coverage.total, 1)} tone={props.busy ? "accent" : "neutral"} />
      <View class="min-h-7 flex-row flex-wrap items-center justify-between gap-x-2">
        <Text class="tabular-nums text-xs text-fg-muted">{empty() ? "—" : t("monitor.lumen.coverage.numbers", { understood: props.coverage.understood, total: props.coverage.total })}</Text>
        <If when={reindexable.has(props.coverage.capability) && !empty()}>
          {/* web/'s ghost `sm` Button, whose accessible name names the capability. */}
          <Pressable
            label={t("monitor.lumen.coverage.reindexNamed", { capability: label() })}
            disabled={props.disabled}
            onPress={() => props.onReindex(props.coverage.capability)}
            class={`group h-7 flex-row items-center justify-center gap-1.5 rounded-md border border-transparent px-2.5 ${motion.colors} hover:bg-hover active:bg-active`}
          >
            <Icon name="lucide/refresh-ccw" size={16} class="text-fg-muted group-hover:text-fg" />
            <Text class="text-sm font-medium text-fg-muted group-hover:text-fg">{t("monitor.lumen.coverage.reindex")}</Text>
          </Pressable>
        </If>
      </View>
      <If when={props.noNodeProvides && !empty()}>
        <Text class="text-xs text-fg-muted">{t("monitor.lumen.coverage.noNode")}</Text>
      </If>
    </View>
  );
}

function NodeRow(props: { node: LumenNodeFact }) {
  return (
    <View class="flex-row items-baseline justify-between gap-3 border-b border-border py-2.5">
      <Text class="min-w-0 flex-1 truncate text-sm font-medium text-fg">{props.node.id}</Text>
      <Text class="shrink-0 tabular-nums text-xs text-fg-muted">
        {props.node.verdict !== "active" ? stateLabel(props.node.verdict) : props.node.ratePerMinute === null ? "—" : t("monitor.lumen.nodes.rate", { value: props.node.ratePerMinute })}
      </Text>
    </View>
  );
}

/** A warning line of the attention section: web/'s TriangleAlert and a sentence. */
function AttentionLine(props: { sentence: string; caption?: string | null }) {
  return (
    <View class="flex-row items-start gap-2">
      <View class="mt-0.5 shrink-0">
        <Icon name="lucide/triangle-alert" size={16} class="text-warning" />
      </View>
      <View class="min-w-0 flex-1">
        <Text class="text-sm text-fg">{props.sentence}</Text>
        <If when={Boolean(props.caption)}>
          <Text class="text-xs text-fg-muted">{props.caption!}</Text>
        </If>
      </View>
    </View>
  );
}

/** web/'s LumenSummaryPanel: what needs attention, coverage per capability, the nodes, the subject. */
function LumenSummaryPanel(props: {
  facts: LumenFacts;
  busy: boolean;
  reindexDisabled: boolean;
  onReindex: (capability: LumenCapability) => void;
  stacked: boolean;
  /** Whether there is a map, and the one subject lit on it. */
  mapped: boolean;
  subject: Region | null;
  correct: Correct;
}) {
  const attention = () => props.facts.nodes.items.filter((node) => node.verdict === "unavailable" || node.verdict === "incompatible");
  const active = computed(() => new Set(props.facts.nodes.items.filter((node) => node.verdict === "active").flatMap((node) => node.capabilities)));
  const rows = () => props.facts.coverage.items.filter((item) => item.capability !== "video_semantic" || item.total > 0);
  const nodesKnown = () => props.facts.nodes.status === "ready";
  return (
    <SidePanel width={240} stacked={props.stacked} label={t("monitor.lumen.panel.label")}>
      <View class="pt-4">
        <If when={attention().length > 0 || props.facts.nodes.discoveryDegraded}>
          <View web={{ element: "section" }} class="gap-2 border-b border-border pb-4">
            <LabelText tone="muted" role="header" accessibilityLevel={3}>
              {t("ledger.attention.label")}
            </LabelText>
            <Each of={attention()} key={(node) => node.id}>
              {(node) => (
                <AttentionLine
                  sentence={node().verdict === "incompatible" ? t("monitor.lumen.attention.incompatible", { node: node().id }) : t("monitor.lumen.attention.unavailable", { node: node().id })}
                  caption={node().errorCode ? errorCodeLabel(node().errorCode!) : null}
                />
              )}
            </Each>
            <If when={props.facts.nodes.discoveryDegraded}>
              <AttentionLine sentence={t("monitor.capabilities.discovery.degraded")} />
            </If>
          </View>
        </If>

        <View web={{ element: "section" }} accessibilityLabel={t("monitor.lumen.coverage.label")}>
          <LabelText tone="muted" role="header" accessibilityLevel={3} class="pb-1 pt-1">
            {t("monitor.lumen.coverage.label")}
          </LabelText>
          <If when={props.facts.coverage.status === "loading"}>
            <View accessibilityState={{ busy: true }} class="gap-3 py-3">
              <Skeleton width={128} height={16} />
              {/* A full-width bar skeleton (Skeleton takes a width in points only). */}
              <View accessibilityElementsHidden class="h-1 rounded-md bg-bg-sunken" />
              <Skeleton width={80} height={16} />
            </View>
          </If>
          <If when={props.facts.coverage.status === "error"}>
            <Alert tone="warning">{t("monitor.lumen.coverage.error")}</Alert>
          </If>
          <If when={props.facts.coverage.status === "ready"}>
            <Each of={rows()} key={(coverage) => coverage.capability}>
              {(coverage) => (
                <CoverageRow
                  coverage={coverage()}
                  busy={props.busy && (coverage().capability === "semantic" || coverage().capability === "video_semantic")}
                  noNodeProvides={nodesKnown() && active().size > 0 && !active().has(coverage().capability)}
                  disabled={props.reindexDisabled}
                  onReindex={props.onReindex}
                />
              )}
            </Each>
          </If>
        </View>

        <View web={{ element: "section" }} accessibilityLabel={t("monitor.lumen.nodes.label")} class="pt-4">
          <LabelText tone="muted" role="header" accessibilityLevel={3} class="pb-1">
            {t("monitor.lumen.nodes.label")}
          </LabelText>
          <If when={props.facts.nodes.status === "loading"}>
            <View accessibilityState={{ busy: true }} class="my-2.5">
              <Skeleton width={160} height={16} />
            </View>
          </If>
          <If when={props.facts.nodes.status === "error"}>
            <Text class="py-2 text-xs text-fg-muted">{t("monitor.lumen.nodes.error")}</Text>
          </If>
          <If when={props.facts.nodes.status === "ready"}>
            <If when={props.facts.nodes.items.length > 0} else={<Text class="py-2 text-xs text-fg-muted">{t("monitor.lumen.nodes.none")}</Text>}>
              <Each of={props.facts.nodes.items} key={(node) => node.id}>
                {(node) => <NodeRow node={node()} />}
              </Each>
            </If>
          </If>
        </View>

        <View web={{ element: "section" }} class="gap-2 pt-4">
          <LabelText tone="muted" role="header" accessibilityLevel={3}>
            {t("monitor.lumen.subject.label")}
          </LabelText>
          <If when={props.subject} else={<Text class="text-xs text-fg-muted">{props.mapped ? t("monitor.lumen.subject.choose") : t("monitor.lumen.subject.unavailable")}</Text>}>
            {(region) => <SubjectName region={region()} correct={props.correct} />}
          </If>
        </View>
      </View>
    </SidePanel>
  );
}

/**
 * web/'s ReindexDialog: by default only the assets not yet understood are
 * read; the checkbox widens it to every asset. While the request runs the
 * dialog cannot be dismissed, and a failure stays inside it.
 */
function ReindexDialog(props: {
  capability: LumenCapability;
  coverage: LumenCoverage | undefined;
  queuedJobs: number;
  pending: boolean;
  error: string;
  onClose: () => void;
  onConfirm: (missingOnly: boolean) => void;
}) {
  const everything = signal(false);
  const total = () => props.coverage?.total ?? 0;
  const missing = () => Math.max(total() - (props.coverage?.understood ?? 0), 0);
  return (
    <Dialog
      open
      size="sm"
      title={t("monitor.lumen.reindex.title", { capability: capabilityLabel[props.capability]() })}
      description={everything() ? tn("monitor.lumen.reindex.all", total()) : tn("monitor.lumen.reindex.missing", missing())}
      dismissible={!props.pending}
      error={props.error || undefined}
      onClose={() => (props.pending ? undefined : props.onClose())}
      footer={
        <>
          <Button label={t("common.cancel")} disabled={props.pending} onPress={props.onClose} />
          <Button variant="primary" label={t("monitor.lumen.reindex.confirm")} pending={props.pending} onPress={() => props.onConfirm(!everything())} />
        </>
      }
    >
      <View class="gap-3">
        <If when={props.queuedJobs > 0}>
          <Alert tone="warning">{tn("monitor.lumen.reindex.queued", props.queuedJobs)}</Alert>
        </If>
        <Checkbox label={t("monitor.lumen.reindex.everything")} checked={everything()} disabled={props.pending} onChange={everything.set} />
      </View>
    </Dialog>
  );
}

export function LumenPage() {
  useBreadcrumbs(() => [{ label: t("shell.nav.lumen") }]);
  const facts = signal<LumenFacts>({ coverage: { status: "loading", items: [], reindexJobs: 0 }, nodes: { status: "loading", items: [], discoveryDegraded: false } });
  const reindexing = signal<LumenCapability | null>(null);
  const rebuildPending = signal(false);
  const rebuildError = signal("");
  // A failed read keeps the last facts it had; only a first failure is an error.
  const readCoverage = () =>
    loadCoverage().then(
      (coverage) => facts.set({ ...facts(), coverage: { status: "ready", ...coverage } }),
      () => (facts().coverage.status === "ready" ? undefined : facts.set({ ...facts(), coverage: { ...facts().coverage, status: "error" } })),
    );
  const readNodes = () =>
    loadNodes().then(
      (nodes) => facts.set({ ...facts(), nodes: { status: "ready", ...nodes } }),
      () => (facts().nodes.status === "ready" ? undefined : facts.set({ ...facts(), nodes: { ...facts().nodes, status: "error" } })),
    );
  poll(15_000, readCoverage);
  poll(5_000, readNodes);

  const sentence = computed(() => statusSentence(facts()));
  const busy = computed(() => lumenStatus(facts()).kind === "reading");

  const map = readMeaningMap();
  const regions = computed(() => readRegions(map.regions(), locale()));
  const query = signal("");
  /** The subject whose chip is pressed. */
  const chip = signal<string | null>(null);
  const look = signal<Box | null>(null);
  /** How much of the map's lower edge the status sentence takes. */
  const foot = signal(0);
  const selected = signal<string | null>(null);
  const hovered = signal<string | null>(null);
  const chosen = readAsset(selected);
  // A pointer that only passes over an asset does not ask for it.
  const passing = readAsset(hovered, 200);
  const beside = computed(() => {
    const found = hovered() ? passing() : chosen();
    return found && found !== "failed" ? found.neighbours.map((neighbour) => neighbour.asset_id) : [];
  });
  const found = computed(() => (chip() ? regions().filter(({ id }) => id === chip()) : searchRegions(regions(), query())));
  const lit = computed(() => (found().length ? withInner(regions(), (region) => found().includes(region)) : null));
  const noMatch = () => map.status() === "ready" && !chip() && query().trim() !== "" && found().length === 0;
  // A hidden subject keeps its chip while it is lit, so its name can be shown again.
  const chips = computed(() => {
    const offered = subjects(regions());
    const pressed = regions().find(({ id }) => id === chip());
    return !pressed || offered.includes(pressed) ? offered : [...offered, pressed];
  });
  const press = (region: Region) => {
    const next = chip() === region.id ? null : region;
    chip.set(next?.id ?? null);
    query.set("");
    look.set(next && { ...next });
  };
  const correct: Correct = async (id, change) => {
    // A subject that a search found keeps its light under a name the search may not find.
    if (!chip() && found().length === 1 && found()[0]!.id === id) {
      chip.set(id);
      query.set("");
    }
    await map.correct(id, change);
  };
  const regionOf = (id: string): Region | null => {
    const points = map.points();
    const row = points?.rows.get(id) ?? -1;
    return regions()[row < 0 ? -1 : points!.regions[row]!] ?? null;
  };
  const mapNote = () => {
    if (map.status() === "error") return t("monitor.lumen.status.mapError");
    const known = facts().coverage.status === "ready";
    return map.status() === "none" && known ? t("monitor.lumen.status.mapUnavailable") : undefined;
  };
  // web/'s useWideLayout (640 px) and its `p-3 md:p-4` inset.
  const wide = computed(() => windowSize().width >= 640);
  const inset = computed(() => (windowSize().width >= 768 ? "p-4" : "p-3"));

  const close = () => {
    reindexing.set(null);
    rebuildError.set("");
  };
  async function confirm(capability: LumenCapability, missingOnly: boolean) {
    const task = TASK_OF[capability];
    if (!task) return;
    rebuildPending.set(true);
    rebuildError.set("");
    try {
      const disabled = await rebuildIndexes(task, missingOnly);
      close();
      readCoverage();
      if (disabled.length > 0) {
        const names = disabled.map((key) => {
          const found = (Object.keys(TASK_OF) as LumenCapability[]).find((name) => TASK_OF[name] === key);
          return found ? capabilityLabel[found]() : key;
        });
        toast(t("monitor.lumen.reindex.disabled", { names: names.join(", ") }));
      }
    } catch (error) {
      rebuildError.set(localizeAPIProblem(error, t("monitor.lumen.reindex.failed")));
    } finally {
      rebuildPending.set(false);
    }
  }

  const panel = (stacked: boolean) => (
    <If
      when={selected()}
      else={
        <LumenSummaryPanel
          facts={facts()}
          busy={busy()}
          reindexDisabled={facts().coverage.status === "error" || rebuildPending()}
          onReindex={reindexing.set}
          stacked={stacked}
          mapped={map.status() === "ready"}
          subject={found().length === 1 ? found()[0]! : null}
          correct={correct}
        />
      }
    >
      {(id) => <AssetPanel id={id()} found={chosen()} region={regionOf(id())} stacked={stacked} correct={correct} onBack={() => selected.set(null)} onSelect={selected.set} />}
    </If>
  );
  return (
    // The map sits on the achromatic canvas; inside the page's inset it is
    // framed like a Group (web/'s rounded, hairline-bordered Workbench).
    <View class={`min-h-0 flex-1 ${inset()}`}>
      <View class="min-h-0 flex-1 overflow-hidden rounded-lg border border-border">
        <WorkbenchPage surround="canvas" panel={wide() ? panel(false) : null} footer={wide() ? null : panel(true)}>
          <View class="shrink-0 flex-row flex-wrap items-center gap-x-4 gap-y-2 border-b border-border bg-bg px-4 py-3">
            <Text role="header" accessibilityLevel={1} class="text-base font-semibold text-fg">
              {t("shell.nav.lumen")}
            </Text>
            <View class="w-48 max-w-full">
              <SearchField
                size="sm"
                disabled={map.status() !== "ready"}
                label={t("monitor.lumen.search.label")}
                placeholder={t("monitor.lumen.search.placeholder")}
                value={query()}
                onChange={(next) => {
                  query.set(next);
                  chip.set(null);
                }}
                onSubmit={() => found().length > 0 && look.set(around(found()))}
              />
            </View>
            <If when={chips().length > 0}>
              <View role="group" accessibilityLabel={t("monitor.lumen.chips.label")} class="max-w-full flex-row flex-wrap gap-1">
                <Each of={chips()} key={(region) => region.id}>
                  {(region) => <Button size="sm" variant="ghost" label={region().name!} pressed={chip() === region().id} onPress={() => press(region())} />}
                </Each>
              </View>
            </If>
            <If when={noMatch()}>
              <Text role="status" class="text-xs text-fg-muted">
                {t("monitor.lumen.search.noMatch")}
              </Text>
            </If>
          </View>
          <View class="relative min-h-0 flex-1">
            <If when={map.points()} else={<View role="image" accessibilityLabel={t("monitor.lumen.map.labelUnavailable")} class="absolute inset-0" />}>
              {(points) => (
                <MeaningMap
                  points={points()}
                  arrived={map.arrived()}
                  regions={regions()}
                  waiting={map.waiting()}
                  lit={lit()}
                  look={look()}
                  selected={selected()}
                  beside={beside()}
                  foot={foot()}
                  label={map.status() === "ready" ? t("monitor.lumen.map.label") : t("monitor.lumen.map.labelUnavailable")}
                  onSelect={selected.set}
                  onHover={hovered.set}
                />
              )}
            </If>
            {/* The foot: the status sentence on a raised chip. */}
            <View class="absolute inset-x-0 bottom-0 flex-row px-2 py-3" style={{ pointerEvents: "box-none" }} onLayout={({ bounds }) => foot.set(bounds.size.height)}>
              <View testID="lumen-status" class="min-w-0 max-w-full shrink rounded-md border border-border bg-bg-raised px-2 py-1">
                <StatusSentence tone={sentence().tone} caption={mapNote()}>
                  {sentence().text}
                </StatusSentence>
              </View>
            </View>
          </View>
        </WorkbenchPage>
      </View>
      <If when={reindexing()}>
        {(capability) => (
          <ReindexDialog
            capability={capability()}
            coverage={facts().coverage.items.find((item) => item.capability === capability())}
            queuedJobs={facts().coverage.reindexJobs}
            pending={rebuildPending()}
            error={rebuildError()}
            onClose={close}
            onConfirm={(missingOnly) => void confirm(capability(), missingOnly)}
          />
        )}
      </If>
    </View>
  );
}
