import type { TFunction } from "i18next";
import type { ProcessingSummary } from "../api/useProcessing";

/**
 * What the processing snapshot says, reduced to the few numbers a person reads.
 *
 * Files come from the overview (distinct files, never a sum over stages, which
 * would count one file once per stage). Updates are the Catalog's own work
 * (events, places, text search, backup) and are counted apart because they are
 * not files.
 */
export interface ProcessingFacts {
  failedFiles: number;
  failedUpdates: number;
  waitingFiles: number;
  waitingUpdates: number;
  /** Deliveries running now; decides whether waiting work is "in progress". */
  running: number;
}

export type ProcessingTone = "ok" | "busy" | "attention";

export function processingFacts(summary: ProcessingSummary): ProcessingFacts {
  const overview = summary.overview ?? {};
  const failedUpdates = (summary.stages ?? [])
    .filter((stage) => stage.group === "catalog")
    .reduce((sum, stage) => sum + (stage.failed ?? 0), 0);
  return {
    failedFiles: overview.failed_media ?? 0,
    failedUpdates,
    waitingFiles: overview.media_in_progress ?? 0,
    waitingUpdates: overview.catalog_pending ?? 0,
    running: overview.running ?? 0,
  };
}

export function processingTone(facts: ProcessingFacts): ProcessingTone {
  if (facts.failedFiles + facts.failedUpdates > 0) return "attention";
  if (facts.waitingFiles + facts.waitingUpdates + facts.running > 0) return "busy";
  return "ok";
}

function counted(t: TFunction, files: number, updates: number): string {
  const filesText = t("monitor.processing.count.files", "{{count}} file", { count: files });
  const updatesText = t("monitor.processing.count.updates", "{{count}} update", {
    count: updates,
  });
  if (files > 0 && updates > 0) {
    return t("monitor.processing.count.both", "{{files}} and {{updates}}", {
      files: filesText,
      updates: updatesText,
    });
  }
  return updates > 0 ? updatesText : filesText;
}

/** The status sentence: a real sentence with a verb and a full stop, true to the snapshot. */
export function processingSentence(t: TFunction, facts: ProcessingFacts): string {
  const failed = facts.failedFiles + facts.failedUpdates;
  const waiting = facts.waitingFiles + facts.waitingUpdates;
  const clauses: string[] = [];
  if (failed > 0) {
    clauses.push(
      t("monitor.processing.sentence.attention", "{{what}} needs attention", {
        count: failed,
        what: counted(t, facts.failedFiles, facts.failedUpdates),
      }),
    );
  }
  if (waiting > 0) {
    clauses.push(
      facts.running > 0
        ? t("monitor.processing.sentence.inProgress", "{{what}} is in progress", {
            count: waiting,
            what: counted(t, facts.waitingFiles, facts.waitingUpdates),
          })
        : t("monitor.processing.sentence.waiting", "{{what}} is waiting", {
            count: waiting,
            what: counted(t, facts.waitingFiles, facts.waitingUpdates),
          }),
    );
  }
  if (clauses.length === 0) {
    return facts.running > 0
      ? t("monitor.processing.sentence.running", "Processing is under way.")
      : t("monitor.processing.sentence.ok", "Everything is processed.");
  }
  if (clauses.length === 1) {
    return t("monitor.processing.sentence.one", "{{first}}.", { first: clauses[0] });
  }
  return t("monitor.processing.sentence.two", "{{first}} and {{second}}.", {
    first: clauses[0],
    second: clauses[1],
  });
}
