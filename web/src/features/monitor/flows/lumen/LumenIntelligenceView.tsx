import { useCallback, useId, useMemo, useRef, useState, type ReactNode } from "react";
import { WorkbenchPage } from "@/components/page";
import { StatusSentence } from "@/components/ledger";
import { useI18n } from "@/lib/i18n.tsx";
import {
  regionsMatching,
  subjectRegions,
  withDescendants,
  type LumenCapability,
  type LumenFacts,
  type LumenMapAsset,
  type LumenMapState,
} from "../../model/lumenMap";
import { lumenStatus } from "../../model/lumenStatus";
import { LumenBar } from "./LumenBar";
import { LumenAssetPanel, LumenSummaryPanel } from "./LumenPanel";
import { LumenMapCanvas } from "./LumenMapCanvas";
import { useWideLayout } from "./useWideLayout";

export interface LumenIntelligenceViewProps {
  map: LumenMapState;
  facts: LumenFacts;
  onReindex?: (capability: LumenCapability) => void;
  /** A reindex request is in flight. */
  reindexPending?: boolean;
  /** Development controls, drawn at the foot beside the status sentence. */
  devControl?: ReactNode;
}

/**
 * The page as a pure function of its two inputs: the map layers (unavailable
 * today) and the facts that exist today. Everything it says is true of them.
 */
export function LumenIntelligenceView({
  map,
  facts,
  onReindex,
  reindexPending = false,
  devControl,
}: LumenIntelligenceViewProps) {
  const { t } = useI18n();
  const wide = useWideLayout();
  const sentenceId = useId();
  const lookupRef = useRef<(id: string) => LumenMapAsset | undefined>(() => undefined);

  const [query, setQuery] = useState("");
  const [chip, setChip] = useState<string | null>(null);
  const [selected, setSelected] = useState<LumenMapAsset | null>(null);

  const regions = useMemo(() => (map.status === "ready" ? map.regions : []), [map]);
  const subjects = useMemo(() => subjectRegions(regions), [regions]);
  const focus = useMemo(() => {
    const lit = chip ? withDescendants(regions, [chip]) : regionsMatching(regions, query);
    return lit.size > 0 ? lit : null;
  }, [regions, chip, query]);
  const focusRegion = chip ? (regions.find((region) => region.id === chip) ?? null) : null;
  const noMatch = map.status === "ready" && !chip && query.trim() !== "" && focus === null;

  const status = lumenStatus(facts);
  const sentence = ((): string => {
    switch (status.kind) {
      case "loading":
        return t("monitor.lumen.status.loading", "Checking what Lumen has read.");
      case "error":
        return t("monitor.lumen.status.error", "What Lumen has read could not be checked.");
      case "allUnderstood":
        return t("monitor.lumen.status.allUnderstood", {
          count: status.total,
          defaultValue: "All {{count}} assets are understood.",
        });
      case "noNode":
        return t(
          "monitor.lumen.status.noNode",
          "No Lumen node is connected. Everything else works without one.",
        );
      case "empty":
        return t("monitor.lumen.status.empty", "There are no assets for Lumen to read yet.");
      case "noSemantic":
        return t(
          "monitor.lumen.status.noSemantic",
          "No connected Lumen node provides Image Semantic Analysis, so assets are not read.",
        );
      case "reading":
        return t("monitor.lumen.status.reading", {
          count: status.total,
          understood: status.understood,
          defaultValue: "Lumen is reading. {{understood}} of {{count}} assets are understood.",
        });
      case "progress":
        return t("monitor.lumen.status.progress", {
          count: status.total,
          understood: status.understood,
          defaultValue: "{{understood}} of {{count}} assets are understood.",
        });
    }
  })();
  const showMapNote =
    map.status === "unavailable" && status.kind !== "loading" && status.kind !== "error";

  const handleSelect = useCallback((assetId: string | null) => {
    setSelected(assetId ? (lookupRef.current(assetId) ?? null) : null);
  }, []);

  const neighbours = useMemo(() => {
    if (!selected || map.status !== "ready") return [];
    return map.data
      .neighbours(selected.id)
      .map((id) => lookupRef.current(id))
      .filter((asset): asset is LumenMapAsset => asset !== undefined && asset.id !== selected.id)
      .slice(0, 5);
  }, [selected, map]);
  const neighbourNames = useMemo(() => {
    const names = new Map<string, string>();
    if (map.status !== "ready") return names;
    for (const asset of neighbours) {
      const name = map.data.detail(asset.id)?.name;
      if (name) names.set(asset.id, name);
    }
    return names;
  }, [neighbours, map]);

  const wideOnly = wide ? undefined : "border-l-0 border-t";
  const panel =
    selected && map.status === "ready" ? (
      <LumenAssetPanel
        className={wideOnly}
        asset={selected}
        detail={map.data.detail(selected.id)}
        subject={regions.find((region) => region.id === selected.regionId)?.name ?? null}
        neighbours={neighbours}
        neighbourNames={neighbourNames}
        onBack={() => setSelected(null)}
        onOpen={handleSelect}
      />
    ) : (
      <LumenSummaryPanel
        className={wideOnly}
        facts={facts}
        map={map}
        focusRegion={focusRegion}
        busy={status.kind === "reading"}
        reindexDisabled={facts.coverage.status === "error" || reindexPending || !onReindex}
        onReindex={(capability) => onReindex?.(capability)}
      />
    );

  return (
    // The map sits on the achromatic canvas and follows the app theme. Inside
    // the Settings area it keeps the area's inset, framed like a Group, instead
    // of running flush against the sub-navigation.
    <>
      <div className="h-full min-h-0 p-3 md:p-4">
        <WorkbenchPage
          className="overflow-hidden rounded-lg border border-border"
          surround="canvas"
          panel={wide ? panel : undefined}
          footer={wide ? undefined : <div className="max-h-64 overflow-y-auto">{panel}</div>}
        >
          <LumenMapCanvas
            map={map}
            focus={focus}
            selectedId={selected?.id ?? null}
            onSelect={handleSelect}
            lookupRef={lookupRef}
            describedBy={sentenceId}
            label={
              map.status === "ready"
                ? t(
                    "monitor.lumen.map.label",
                    "Map of meaning. Assets that mean the same sit together.",
                  )
                : t(
                    "monitor.lumen.map.labelUnavailable",
                    "Map of meaning. It is not available yet.",
                  )
            }
          />
          <LumenBar
            subjects={subjects}
            query={query}
            onQueryChange={(next) => {
              setQuery(next);
              setChip(null);
            }}
            chip={chip}
            onChipChange={(next) => {
              setChip(next);
              setQuery("");
            }}
            disabled={map.status !== "ready"}
            noMatch={noMatch}
          />
          <div className="pointer-events-none absolute inset-x-0 bottom-0 flex flex-wrap items-end justify-between gap-3 px-2 py-3">
            <div
              id={sentenceId}
              className="pointer-events-auto min-w-0 rounded-md bg-bg-raised px-2 py-1 shadow-overlay"
            >
              <StatusSentence
                tone={status.tone}
                caption={
                  showMapNote
                    ? t(
                        "monitor.lumen.status.mapUnavailable",
                        "The map itself needs positions the Server does not provide yet.",
                      )
                    : undefined
                }
              >
                {sentence}
              </StatusSentence>
            </div>
            {devControl ? <div className="pointer-events-auto">{devControl}</div> : null}
          </div>
        </WorkbenchPage>
      </div>
    </>
  );
}
