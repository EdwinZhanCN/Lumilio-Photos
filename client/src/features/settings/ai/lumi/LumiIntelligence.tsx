// Lumi Intelligence in Settings → AI: what needs attention, each capability
// with how much it has read, its switch and Reindex, and the nodes that read.
import { computed, signal, Text, View, type Accessor } from "nsh";
import { t } from "nsh/i18n";
import type { components } from "lumilio-api";
import { Alert, Badge, Skeleton, type IconName } from "lumilio-ui";
import { Progress, Switch } from "lumilio-ui/controls";
import { AttentionGroup, Group, Row, StatusSentence } from "../../../../components/ledger";
import { Section } from "../../../../components/page";
import { tn } from "../../../../lib/i18n";
import { effectiveLanguage } from "../../../../lib/preferences";
import { localizeAPIProblem } from "../../../../lib/problem";
import { api } from "../../../../lib/session";
import { desktop } from "../../../../platform/desktop";
import { capabilityLabel, verdictLabel } from "./labels";
import { ReindexDialog } from "./ReindexDialog";
import { lumiStatus } from "./status";
import type { LumenCapability, LumenCoverage, LumenFacts, LumenNodeFact } from "./types";

type ML = components["schemas"]["SystemSettingsDTO"]["ml"];
type SwitchKey = "semantic_enabled" | "video_semantic_enabled" | "face_enabled" | "ocr_enabled" | "bioclip_enabled";

const CAPABILITIES: { capability: LumenCapability; icon: IconName; key: SwitchKey; description: () => string }[] = [
  { capability: "semantic", icon: "semantic", key: "semantic_enabled", description: () => t("settings.aiSettings.taskDescriptions.semantic") },
  { capability: "video_semantic", icon: "video", key: "video_semantic_enabled", description: () => t("settings.aiSettings.taskDescriptions.videoSemantic") },
  { capability: "face", icon: "person", key: "face_enabled", description: () => t("settings.aiSettings.taskDescriptions.face") },
  { capability: "ocr", icon: "ocr", key: "ocr_enabled", description: () => t("settings.aiSettings.taskDescriptions.ocr") },
  { capability: "bioclip", icon: "species", key: "bioclip_enabled", description: () => t("settings.aiSettings.taskDescriptions.bioclip") },
];
/** BioCLIP is not among them: it is read again with the album it feeds. */
const REINDEXABLE: readonly LumenCapability[] = ["semantic", "video_semantic", "face", "ocr"];

const number = (value: number) => new Intl.NumberFormat(effectiveLanguage()).format(value);

/** The capabilities turned on; reading videos needs Image Semantic Analysis too. */
const turnedOn = (ml: ML) => CAPABILITIES.filter(({ capability, key }) => ml[key] && (capability !== "video_semantic" || ml.semantic_enabled)).map(({ capability }) => capability);

/** The sentence that opens the page. */
export function LumiSentence(props: { facts: LumenFacts; ml: ML | null }) {
  const status = computed(() => lumiStatus(props.facts, props.ml && turnedOn(props.ml)));
  const text = () => {
    const { kind, total, understood, waiting } = status();
    switch (kind) {
      case "loading":
        return t("settings.aiSettings.lumi.status.loading");
      case "error":
        return t("settings.aiSettings.lumi.status.error");
      case "allUnderstood":
        return tn("settings.aiSettings.lumi.status.allUnderstood", total);
      case "off":
        return tn("settings.aiSettings.lumi.status.off", total, { understood });
      case "noNode":
        return t("settings.aiSettings.lumi.status.noNode");
      case "empty":
        return t("settings.aiSettings.lumi.status.empty");
      case "waiting":
        return tn("settings.aiSettings.lumi.status.waiting", waiting);
      case "reading":
        return tn("settings.aiSettings.lumi.status.reading", total, { understood });
      case "progress":
        return tn("settings.aiSettings.lumi.status.progress", total, { understood });
    }
  };
  return <StatusSentence tone={status().tone}>{text()}</StatusSentence>;
}

/** The nodes that cannot be used; there only while there are any. */
export function LumiAttention(props: { nodes: LumenFacts["nodes"] }) {
  const failing = () => props.nodes.items.filter((node) => node.verdict === "unavailable" || node.verdict === "incompatible");
  return (
    <AttentionGroup show={failing().length > 0 || props.nodes.discoveryDegraded}>
      <Each of={failing()} key={(node) => node.id}>
        {(node) =>
          node().verdict === "incompatible" ? (
            <Row
              icon="lucide/triangle-alert"
              name={t("settings.aiSettings.lumi.attention.incompatible", { node: node().id })}
              description={t("settings.aiSettings.lumi.attention.incompatibleAdvice")}
            />
          ) : (
            <Row icon="lucide/triangle-alert" name={t("settings.aiSettings.lumi.attention.unavailable", { node: node().id })} description={t("settings.aiSettings.lumi.attention.unavailableAdvice")} />
          )
        }
      </Each>
      <If when={props.nodes.discoveryDegraded}>
        <Row icon="lucide/triangle-alert" name={t("settings.aiSettings.lumi.attention.degraded")} />
      </If>
    </AttentionGroup>
  );
}

/** How much one capability has read, and that the connected nodes do not provide it. */
function Coverage(props: { name: string; coverage: LumenCoverage | undefined; noNode: boolean }) {
  return (
    <If when={props.coverage && props.coverage.total > 0 ? props.coverage : null} else={<Text class="text-sm text-fg-faint">—</Text>}>
      {(coverage) => (
        <View class="w-40 gap-1">
          <Text class="tabular-nums text-sm text-fg-muted">
            {coverage().understood >= coverage().total
              ? t("settings.aiSettings.lumi.coverage.all", { total: number(coverage().total) })
              : t("settings.aiSettings.lumi.coverage.numbers", { understood: number(coverage().understood), total: number(coverage().total) })}
          </Text>
          <Progress label={props.name} value={coverage().understood} max={coverage().total} tone="neutral" />
          <If when={props.noNode && coverage().understood < coverage().total}>
            <Text class="text-xs text-warning">{t("settings.aiSettings.lumi.coverage.noNode")}</Text>
          </If>
        </View>
      )}
    </If>
  );
}

function CapabilitySection(props: { facts: LumenFacts; ml: ML; onChange: (ml: ML) => void; readCoverage: () => void }) {
  const reindexing = signal<LumenCapability | null>(null);
  const saving = signal(false);
  const error = signal("");
  // Reading videos uses the model and the space of Image Semantic Analysis, so
  // it shows, and runs, only while that is on.
  const rows = computed(() => CAPABILITIES.filter(({ capability }) => capability !== "video_semantic" || props.ml.semantic_enabled));
  const coverageOf = (capability: LumenCapability) => props.facts.coverage.items.find((item) => item.capability === capability);
  const provided = computed(() => new Set(props.facts.nodes.items.filter((node) => node.verdict === "active").flatMap((node) => node.capabilities)));
  const noNode = (capability: LumenCapability) => props.facts.nodes.status === "ready" && !provided().has(capability);

  async function change(key: SwitchKey, on: boolean) {
    saving.set(true);
    error.set("");
    try {
      const { data, error: problem } = await api.PATCH("/api/v1/settings/system", { body: { ml: { [key]: on } } });
      if (!data) throw problem;
      props.onChange(data.ml);
      // The switches decide which assets wait.
      props.readCoverage();
    } catch (failure) {
      error.set(localizeAPIProblem(failure, t("settings.aiSettings.lumi.switchFailed")));
    } finally {
      saving.set(false);
    }
  }

  return (
    <Section label={t("settings.aiSettings.mlTitle")} description={t("settings.aiSettings.mlDescription")}>
      <If when={error()}>{(message) => <Alert tone="danger">{message()}</Alert>}</If>
      <If when={props.facts.coverage.status === "error"}>
        <Alert tone="warning">{t("settings.aiSettings.lumi.coverage.error")}</Alert>
      </If>
      <Group label={t("settings.aiSettings.mlTitle")} columns={[{ label: t("settings.aiSettings.lumi.coverage.label"), width: 160 }]} nameMinWidth={200}>
        <Each of={rows()} key={(row) => row.capability}>
          {(row) => {
            const name = () => capabilityLabel[row().capability]();
            const on = () => Boolean(props.ml[row().key]);
            const reindexable = () => REINDEXABLE.includes(row().capability);
            return (
              <Row
                icon={row().icon}
                name={name()}
                description={row().description()}
                cells={[<Coverage name={name()} coverage={coverageOf(row().capability)} noNode={on() && provided().size > 0 && noNode(row().capability)} />]}
                action={
                  <>
                    <Switch hideLabel label={name()} checked={on()} disabled={saving()} onChange={(next) => void change(row().key, next)} />
                    {/* The room of the menu the other rows have, so the switches line up. */}
                    <If when={!reindexable()}>
                      <View class="w-7" />
                    </If>
                  </>
                }
                menuLabel={t("settings.aiSettings.lumi.coverage.more", { capability: name() })}
                menu={
                  reindexable()
                    ? [
                        {
                          id: "reindex",
                          label: t("settings.aiSettings.lumi.coverage.reindex"),
                          icon: "lucide/refresh-ccw",
                          disabled: !on() || noNode(row().capability) || !coverageOf(row().capability)?.total,
                        },
                      ]
                    : undefined
                }
                onMenuSelect={() => reindexing.set(row().capability)}
              />
            );
          }}
        </Each>
      </Group>
      <If when={reindexing()}>
        {(capability) => (
          <ReindexDialog
            capability={capability()}
            coverage={coverageOf(capability())}
            queuedJobs={props.facts.coverage.reindexJobs}
            onClose={() => reindexing.set(null)}
            onStarted={props.readCoverage}
          />
        )}
      </If>
    </Section>
  );
}

function NodeRow(props: { node: LumenNodeFact }) {
  const reads = () =>
    props.node.capabilities
      .filter((capability) => capability !== "video_semantic")
      .map((capability) => capabilityLabel[capability]())
      .join(", ");
  const badge = () => {
    const { verdict } = props.node;
    return verdict === "active" ? null : <Badge tone={verdict === "unavailable" || verdict === "incompatible" ? "warning" : "neutral"}>{verdictLabel[verdict]()}</Badge>;
  };
  return (
    <Row
      icon="computer"
      name={props.node.id}
      description={reads() || undefined}
      cells={[props.node.ratePerMinute === null ? null : t("settings.aiSettings.lumi.nodes.rate", { value: number(props.node.ratePerMinute) })]}
      state={badge()}
    />
  );
}

function NodeSection(props: { nodes: LumenFacts["nodes"]; navigate: (path: string) => void }) {
  return (
    <Section label={t("settings.aiSettings.lumi.nodes.label")} description={t("settings.aiSettings.lumi.nodes.description")}>
      <If when={props.nodes.status !== "loading"} else={<Skeleton height={44} />}>
        <Group label={t("settings.aiSettings.lumi.nodes.label")} columns={[{ label: t("settings.aiSettings.lumi.nodes.rateLabel"), align: "right", width: 112 }]} nameMinWidth={160}>
          <If
            when={props.nodes.items.length > 0}
            else={<Row nameTone="muted" name={props.nodes.status === "error" ? t("settings.aiSettings.lumi.nodes.error") : t("settings.aiSettings.lumi.nodes.none")} />}
          >
            <Each of={props.nodes.items} key={(node) => node.id}>
              {(node) => <NodeRow node={node()} />}
            </Each>
          </If>
        </Group>
        {/* Installing and running Lumi on this computer is the desktop app's own section. */}
        <If when={Boolean(desktop)}>
          <Group>
            <Row
              icon="computer"
              name={t("settings.aiSettings.lumi.nodes.thisComputer")}
              description={t("settings.aiSettings.lumi.nodes.thisComputerDescription")}
              onPress={() => props.navigate("/settings/desktop")}
            />
          </Group>
        </If>
      </If>
    </Section>
  );
}

export function LumiIntelligence(props: { facts: Accessor<LumenFacts>; ml: ML; onChange: (ml: ML) => void; readCoverage: () => void; navigate: (path: string) => void }) {
  return (
    <>
      <CapabilitySection facts={props.facts()} ml={props.ml} onChange={props.onChange} readCoverage={props.readCoverage} />
      <NodeSection nodes={props.facts().nodes} navigate={props.navigate} />
    </>
  );
}
