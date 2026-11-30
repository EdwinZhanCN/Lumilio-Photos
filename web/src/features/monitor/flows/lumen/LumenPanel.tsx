import { ArrowLeft, RefreshCcw, TriangleAlert } from "lucide-react";
import { Alert, Button, InlineEdit, ProgressBar, Skeleton } from "@lumilio/ui";
import { SidePanel } from "@/components/page";
import { DefinitionList } from "@/components/ledger";
import { useI18n } from "@/lib/i18n.tsx";
import { errorCodeLabel, stateLabel } from "../../model/capabilityVocabulary";
import type {
  LumenAssetDetail,
  LumenCapability,
  LumenCoverage,
  LumenFacts,
  LumenMapAsset,
  LumenMapState,
  LumenNodeFact,
  LumenRegion,
} from "../../model/lumenMap";
import { capabilityLabel, reindexable } from "./capabilityLabels";
import { ThumbnailView } from "./ThumbnailView";

const labelClass = "text-label text-on-media-muted";
const ruleClass = "border-b border-on-media-border";

function CoverageRow({
  coverage,
  busy,
  noNodeProvides,
  disabled,
  onReindex,
}: {
  coverage: LumenCoverage;
  busy: boolean;
  noNodeProvides: boolean;
  disabled: boolean;
  onReindex: (capability: LumenCapability) => void;
}) {
  const { t } = useI18n();
  const label = capabilityLabel[coverage.capability](t);
  const empty = coverage.total === 0;
  return (
    <div className={`flex flex-col gap-1.5 py-3 ${ruleClass}`}>
      <span className="text-body font-medium">{label}</span>
      <ProgressBar
        value={coverage.understood}
        max={Math.max(coverage.total, 1)}
        tone={busy ? "accent" : "neutral"}
        aria-label={label}
      />
      <div className="flex min-h-7 flex-wrap items-center justify-between gap-x-2">
        <span className="whitespace-nowrap text-caption text-on-media-muted tabular-nums">
          {empty
            ? "—"
            : t("monitor.lumen.coverage.numbers", "{{understood}} of {{total}}", {
                understood: coverage.understood,
                total: coverage.total,
              })}
        </span>
        {reindexable.has(coverage.capability) && !empty ? (
          <Button
            size="sm"
            variant="ghost"
            disabled={disabled}
            leadingIcon={<RefreshCcw />}
            aria-label={t("monitor.lumen.coverage.reindexNamed", "Reindex {{capability}}", {
              capability: label,
            })}
            onClick={() => onReindex(coverage.capability)}
          >
            {t("monitor.lumen.coverage.reindex", "Reindex")}
          </Button>
        ) : null}
      </div>
      {noNodeProvides && !empty ? (
        <span className="text-caption text-on-media-muted">
          {t("monitor.lumen.coverage.noNode", "No connected node provides this.")}
        </span>
      ) : null}
    </div>
  );
}

function NodeRow({ node }: { node: LumenNodeFact }) {
  const { t } = useI18n();
  return (
    <div className={`flex items-baseline justify-between gap-3 py-2.5 ${ruleClass}`}>
      <span className="min-w-0 truncate text-body font-medium">{node.id}</span>
      <span className="shrink-0 text-caption text-on-media-muted tabular-nums">
        {node.verdict !== "active"
          ? stateLabel(t, node.verdict)
          : node.ratePerMinute === null
            ? "—"
            : t("monitor.lumen.nodes.rate", "{{value}} a minute", { value: node.ratePerMinute })}
      </span>
    </div>
  );
}

function attentionSentence(t: ReturnType<typeof useI18n>["t"], node: LumenNodeFact): string {
  return node.verdict === "incompatible"
    ? t("monitor.lumen.attention.incompatible", "{{node}} is incompatible with this Server.", {
        node: node.id,
      })
    : t("monitor.lumen.attention.unavailable", "{{node}} is unavailable.", { node: node.id });
}

interface SummaryProps {
  /** Placement of the docked panel (a top edge instead of a left edge when it sits under the map). */
  className?: string;
  facts: LumenFacts;
  map: LumenMapState;
  /** The lit subject, when exactly one region is lit. */
  focusRegion: LumenRegion | null;
  busy: boolean;
  reindexDisabled: boolean;
  onReindex: (capability: LumenCapability) => void;
}

function SubjectSection({ map, focusRegion }: Pick<SummaryProps, "map" | "focusRegion">) {
  const { t } = useI18n();
  if (map.status !== "ready") {
    return (
      <section className="flex flex-col gap-2 pt-4">
        <h3 className={labelClass}>{t("monitor.lumen.subject.label", "Subject")}</h3>
        <div className="flex gap-2">
          <Button size="sm" disabled>
            {t("monitor.lumen.subject.rename", "Rename")}
          </Button>
          <Button size="sm" disabled>
            {t("monitor.lumen.subject.hide", "Hide name")}
          </Button>
        </div>
        <p className="text-caption text-on-media-muted">
          {t(
            "monitor.lumen.subject.unavailable",
            "Subjects can be renamed or hidden once the Server provides the map.",
          )}
        </p>
      </section>
    );
  }
  if (!focusRegion) {
    return (
      <section className="flex flex-col gap-2 pt-4">
        <h3 className={labelClass}>{t("monitor.lumen.subject.label", "Subject")}</h3>
        <p className="text-caption text-on-media-muted">
          {t("monitor.lumen.subject.choose", "Choose a subject to rename it or hide its name.")}
        </p>
      </section>
    );
  }
  const actions = map.data.regionActions;
  return (
    <section className="flex flex-col gap-2 pt-4">
      <h3 className={labelClass}>{t("monitor.lumen.subject.label", "Subject")}</h3>
      <InlineEdit
        value={focusRegion.name ?? ""}
        aria-label={t("monitor.lumen.subject.nameLabel", "Subject name")}
        validate={(next) =>
          next.trim() ? null : t("monitor.lumen.subject.nameEmpty", "A name cannot be empty.")
        }
        onCommit={(next) => actions.rename(focusRegion.id, next.trim())}
      />
      <Button size="sm" onClick={() => void actions.setHidden(focusRegion.id, !focusRegion.hidden)}>
        {focusRegion.hidden
          ? t("monitor.lumen.subject.show", "Show name")
          : t("monitor.lumen.subject.hide", "Hide name")}
      </Button>
    </section>
  );
}

/** The facts column: coverage per capability, the nodes, and what needs attention. */
export function LumenSummaryPanel({
  className,
  facts,
  map,
  focusRegion,
  busy,
  reindexDisabled,
  onReindex,
}: SummaryProps) {
  const { t } = useI18n();
  const activeCapabilities = new Set(
    facts.nodes.items
      .filter((node) => node.verdict === "active")
      .flatMap((node) => node.capabilities),
  );
  const nodesKnown = facts.nodes.status === "ready";
  const attention = facts.nodes.items.filter(
    (node) => node.verdict === "unavailable" || node.verdict === "incompatible",
  );
  const rows = facts.coverage.items.filter(
    (item) => item.capability !== "video_semantic" || item.total > 0,
  );

  return (
    <SidePanel
      width={240}
      onMedia
      className={className}
      aria-label={t("monitor.lumen.panel.label", "Lumen facts")}
    >
      <div className="flex flex-col pt-4">
        {attention.length > 0 || facts.nodes.discoveryDegraded ? (
          <section className={`flex flex-col gap-2 pb-4 ${ruleClass}`}>
            <h3 className={labelClass}>{t("ledger.attention.label", "Needs attention")}</h3>
            {attention.map((node) => (
              <div key={node.id} className="flex items-start gap-2">
                <TriangleAlert aria-hidden className="mt-0.5 size-4 shrink-0 text-warning" />
                <div className="flex min-w-0 flex-col">
                  <span className="text-body">{attentionSentence(t, node)}</span>
                  {node.errorCode ? (
                    <span className="text-caption text-on-media-muted">
                      {errorCodeLabel(t, node.errorCode)}
                    </span>
                  ) : null}
                </div>
              </div>
            ))}
            {facts.nodes.discoveryDegraded ? (
              <div className="flex items-start gap-2">
                <TriangleAlert aria-hidden className="mt-0.5 size-4 shrink-0 text-warning" />
                <span className="text-body">
                  {t("monitor.capabilities.discovery.degraded", "Lumen discovery is degraded")}
                </span>
              </div>
            ) : null}
          </section>
        ) : null}

        <section className="flex flex-col">
          <h3 className={`${labelClass} pb-1 pt-1`}>
            {t("monitor.lumen.coverage.label", "Understood")}
          </h3>
          {facts.coverage.status === "loading" ? (
            <div className="flex flex-col gap-3 py-3">
              <Skeleton className="h-4 w-32" />
              <Skeleton className="h-1 w-full" />
              <Skeleton className="h-4 w-20" />
            </div>
          ) : facts.coverage.status === "error" ? (
            <Alert tone="warning">
              {t(
                "monitor.lumen.coverage.error",
                "Coverage could not be read. It is tried again every few seconds.",
              )}
            </Alert>
          ) : (
            rows.map((coverage) => (
              <CoverageRow
                key={coverage.capability}
                coverage={coverage}
                busy={
                  busy &&
                  (coverage.capability === "semantic" || coverage.capability === "video_semantic")
                }
                noNodeProvides={
                  nodesKnown &&
                  activeCapabilities.size > 0 &&
                  !activeCapabilities.has(coverage.capability)
                }
                disabled={reindexDisabled}
                onReindex={onReindex}
              />
            ))
          )}
        </section>

        <section className="flex flex-col pt-4">
          <h3 className={`${labelClass} pb-1`}>{t("monitor.lumen.nodes.label", "Nodes")}</h3>
          {facts.nodes.status === "loading" ? (
            <Skeleton className="my-2.5 h-4 w-40" />
          ) : facts.nodes.status === "error" ? (
            <p className="py-2 text-caption text-on-media-muted">
              {t("monitor.lumen.nodes.error", "Nodes could not be read.")}
            </p>
          ) : facts.nodes.items.length === 0 ? (
            <p className="py-2 text-caption text-on-media-muted">
              {t("monitor.lumen.nodes.none", "None connected.")}
            </p>
          ) : (
            facts.nodes.items.map((node) => <NodeRow key={node.id} node={node} />)
          )}
        </section>

        <SubjectSection map={map} focusRegion={focusRegion} />
      </div>
    </SidePanel>
  );
}

interface AssetPanelProps {
  className?: string;
  asset: LumenMapAsset;
  detail: LumenAssetDetail | null;
  subject: string | null;
  neighbours: readonly LumenMapAsset[];
  neighbourNames: ReadonlyMap<string, string>;
  onBack: () => void;
  onOpen: (assetId: string) => void;
}

/** One selected asset: its picture, what Lumen found in it, and the five beside it. */
export function LumenAssetPanel({
  className,
  asset,
  detail,
  subject,
  neighbours,
  neighbourNames,
  onBack,
  onOpen,
}: AssetPanelProps) {
  const { t } = useI18n();
  const name = detail?.name ?? t("monitor.lumen.asset.unnamed", "Asset");
  return (
    <SidePanel width={240} onMedia className={className} aria-label={name}>
      <div className="flex flex-col gap-3 pt-4">
        <Button
          size="sm"
          variant="ghost"
          className="self-start"
          leadingIcon={<ArrowLeft />}
          onClick={onBack}
        >
          {t("monitor.lumen.asset.back", "Back to summary")}
        </Button>
        <ThumbnailView thumbnail={asset.thumbnail} color={asset.color} size={208} label={name} />
        <span className="break-words text-body font-medium">{name}</span>
        {detail ? (
          <DefinitionList
            onMedia
            labelWidth={72}
            items={[
              { label: t("monitor.lumen.asset.subject", "Subject"), value: subject },
              {
                label: t("monitor.lumen.asset.faces", "People"),
                value: detail.faces > 0 ? detail.faces : null,
              },
              { label: t("monitor.lumen.asset.text", "Text"), value: detail.text },
              {
                label: t("monitor.lumen.asset.species", "Species"),
                value: detail.species.length > 0 ? detail.species.join(", ") : null,
              },
            ]}
          />
        ) : (
          <p className="text-caption text-on-media-muted">
            {t("monitor.lumen.asset.noDetail", "Lumen has no findings for this asset yet.")}
          </p>
        )}
        <h3 className={`${labelClass} pt-1`}>{t("monitor.lumen.asset.beside", "Sits beside")}</h3>
        <div className="flex flex-wrap gap-0.5">
          {neighbours.length === 0 ? (
            <span className="text-caption text-on-media-muted">—</span>
          ) : (
            neighbours.map((neighbour) => {
              const label =
                neighbourNames.get(neighbour.id) ?? t("monitor.lumen.asset.unnamed", "Asset");
              return (
                <button
                  key={neighbour.id}
                  type="button"
                  aria-label={label}
                  className="rounded-sm"
                  onClick={() => onOpen(neighbour.id)}
                >
                  <ThumbnailView
                    thumbnail={neighbour.thumbnail}
                    color={neighbour.color}
                    size={40}
                    label=""
                  />
                </button>
              );
            })
          )}
        </div>
      </div>
    </SidePanel>
  );
}
