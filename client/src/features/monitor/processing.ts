// web/'s processing model (processingStatus.ts, stageVocabulary.ts,
// stageCounts.ts): the few numbers a person reads from the processing
// snapshot, the status sentence, and the stages' words. The facts are copied;
// the sentences use this app's t/tn instead of i18next's defaults.
import type { components } from "lumilio-api";
import { t } from "nsh/i18n";
import { tn } from "../../lib/i18n";

export type ProcessingSummary = components["schemas"]["Summary"];
export type ProcessingStage = components["schemas"]["StageSummary"];
export type ProcessingItem = components["schemas"]["Item"];

export interface ProcessingFacts {
  failedFiles: number;
  failedUpdates: number;
  waitingFiles: number;
  waitingUpdates: number;
  /** Files that only wait for a Lumi node; they are not among the waiting. */
  awaitingLumi: number;
  running: number;
}

export function processingFacts(summary: ProcessingSummary): ProcessingFacts {
  const overview = (summary as { overview?: { failed_media?: number; media_in_progress?: number; catalog_pending?: number; awaiting_node?: number; running?: number } }).overview ?? {};
  const failedUpdates = ((summary as { stages?: ProcessingStage[] }).stages ?? []).filter((stage) => stage.group === "catalog").reduce((sum, stage) => sum + (stage.failed ?? 0), 0);
  return {
    failedFiles: overview.failed_media ?? 0,
    failedUpdates,
    waitingFiles: Math.max(0, (overview.media_in_progress ?? 0) - (overview.awaiting_node ?? 0)),
    waitingUpdates: overview.catalog_pending ?? 0,
    awaitingLumi: overview.awaiting_node ?? 0,
    running: overview.running ?? 0,
  };
}

export type ProcessingTone = "ok" | "busy" | "attention";
export function processingTone(facts: ProcessingFacts): ProcessingTone {
  if (facts.failedFiles + facts.failedUpdates + facts.awaitingLumi > 0) return "attention";
  if (facts.waitingFiles + facts.waitingUpdates + facts.running > 0) return "busy";
  return "ok";
}

function counted(files: number, updates: number): string {
  const filesText = tn("monitor.processing.count.files", files);
  const updatesText = tn("monitor.processing.count.updates", updates);
  if (files > 0 && updates > 0) return t("monitor.processing.count.both", { files: filesText, updates: updatesText });
  return updates > 0 ? updatesText : filesText;
}

/** The status sentence: a real sentence with a verb and a full stop, true to the snapshot. */
export function processingSentence(facts: ProcessingFacts): string {
  const failed = facts.failedFiles + facts.failedUpdates;
  const waiting = facts.waitingFiles + facts.waitingUpdates;
  const clauses: string[] = [];
  if (failed > 0) clauses.push(tn("monitor.processing.sentence.attention", failed, { what: counted(facts.failedFiles, facts.failedUpdates) }));
  if (waiting > 0)
    clauses.push(tn(facts.running > 0 ? "monitor.processing.sentence.inProgress" : "monitor.processing.sentence.waiting", waiting, { what: counted(facts.waitingFiles, facts.waitingUpdates) }));
  if (facts.awaitingLumi > 0) clauses.push(tn("monitor.processing.sentence.awaitingLumi", facts.awaitingLumi, { what: counted(facts.awaitingLumi, 0) }));
  if (clauses.length === 0) return facts.running > 0 ? t("monitor.processing.sentence.running") : t("monitor.processing.sentence.ok");
  if (clauses.length === 1) return t("monitor.processing.sentence.one", { first: clauses[0]! });
  if (clauses.length === 3) return t("monitor.processing.sentence.three", { first: clauses[0]!, second: clauses[1]!, third: clauses[2]! });
  return t("monitor.processing.sentence.two", { first: clauses[0]!, second: clauses[1]! });
}

const STAGE_KEYS = {
  import: "monitor.processing.stages.import",
  scan: "monitor.processing.stages.scan",
  metadata: "monitor.processing.stages.metadata",
  thumbnails: "monitor.processing.stages.thumbnails",
  video: "monitor.processing.stages.video",
  analysis: "monitor.processing.stages.analysis",
  events: "monitor.processing.stages.events",
  places: "monitor.processing.stages.places",
  text_search: "monitor.processing.stages.textSearch",
  backup: "monitor.processing.stages.backup",
} as const;
/** A stage's name; a stage this app does not know yet reads "Unknown" (web/'s default). */
export const stageLabel = (id: ProcessingStage["id"] | undefined) => {
  const key = id === undefined ? undefined : (STAGE_KEYS as Partial<Record<string, (typeof STAGE_KEYS)[keyof typeof STAGE_KEYS]>>)[id];
  return key ? t(key) : t("common.unknown");
};

/** A count with its unit: "3 files", "1 update", "2 runs", "1 Repository". */
export function stageCount(unit: ProcessingStage["unit"], count: number): string {
  switch (unit) {
    case "repositories":
      return tn("monitor.processing.units.repository", count);
    case "updates":
      return tn("monitor.processing.units.update", count);
    case "runs":
      return tn("monitor.processing.units.run", count);
    default:
      return tn("monitor.processing.units.file", count);
  }
}

/** What a stage counts, in the plural (web/'s unitLabel): the caption under a stage's name. */
export function unitLabel(unit: ProcessingStage["unit"]): string {
  switch (unit) {
    case "repositories":
      return tn("monitor.processing.units.repositories", 2);
    case "updates":
      return tn("monitor.processing.units.updates", 2);
    case "runs":
      return tn("monitor.processing.units.runs", 2);
    default:
      return tn("monitor.processing.units.files", 2);
  }
}

const RETRYABLE: readonly string[] = ["metadata", "thumbnails", "video", "analysis", "events", "places", "text_search"];
export const isRetryableStage = (id: ProcessingStage["id"]) => RETRYABLE.includes(id);

/** Pipeline task accepted by the per-file reprocess endpoint, per stage (web/'s STAGE_TASK). */
export const STAGE_TASK: Partial<Record<ProcessingStage["id"], string>> = { metadata: "analyze", thumbnails: "derivatives", video: "transcode", analysis: "enrich" };

export function reasonLabel(code: ProcessingItem["reason_code"]): string {
  switch (code) {
    case "unsupported_media":
      return t("monitor.processing.reasons.unsupported");
    case "processing_retry_exhausted":
      return t("monitor.processing.reasons.exhausted");
    default:
      return t("monitor.processing.reasons.failed");
  }
}

/**
 * web/'s formatDiagnosticTime: an absolute time for a support view, `null`
 * when absent, and the raw value when the Server sent something unparseable,
 * because an operator needs to see what arrived.
 */
export function diagnosticTime(value: string | undefined, language: string): string | null {
  if (!value) return null;
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) return value;
  return new Intl.DateTimeFormat(language, { dateStyle: "medium", timeStyle: "short" }).format(parsed);
}
