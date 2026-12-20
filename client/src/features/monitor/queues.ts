// web/'s queue vocabulary (model/queueVocabulary.ts) and formatDuration
// (model/time.ts): the closed macro-job set, a queue's status, the operator's
// diagnostic text (copied verbatim, never localized), and short durations.
import type { components } from "lumilio-api";
import { t } from "nsh/i18n";

export type QueueSummary = components["schemas"]["QueueSummaryDTO"];
export type QueueErrorSample = components["schemas"]["QueueErrorSampleDTO"];

export const MACRO_JOB_KINDS = [
  "ingest_asset",
  "scan_repository_batch",
  "analyze_asset",
  "generate_asset_derivatives",
  "transcode_media",
  "enrich_asset",
  "rebuild_projection_batch",
  "backup_catalog",
] as const;
type MacroJobKind = (typeof MACRO_JOB_KINDS)[number];

export function kindLabel(kind: string | undefined): string {
  const labels: Record<MacroJobKind, () => string> = {
    analyze_asset: () => t("monitor.queueSummary.kinds.analyze_asset"),
    backup_catalog: () => t("monitor.queueSummary.kinds.backup_catalog"),
    enrich_asset: () => t("monitor.queueSummary.kinds.enrich_asset"),
    generate_asset_derivatives: () => t("monitor.queueSummary.kinds.generate_asset_derivatives"),
    ingest_asset: () => t("monitor.queueSummary.kinds.ingest_asset"),
    rebuild_projection_batch: () => t("monitor.queueSummary.kinds.rebuild_projection_batch"),
    scan_repository_batch: () => t("monitor.queueSummary.kinds.scan_repository_batch"),
    transcode_media: () => t("monitor.queueSummary.kinds.transcode_media"),
  };
  const known = kind !== undefined && (MACRO_JOB_KINDS as readonly string[]).includes(kind);
  return known ? labels[kind as MacroJobKind]() : t("monitor.queueSummary.kinds.unknown", { name: kind || t("common.unknown") });
}

export function errorStateLabel(state: string | undefined): string {
  switch (state) {
    case "cancelled":
      return t("monitor.queueSummary.errorStates.cancelled");
    case "discarded":
      return t("monitor.queueSummary.errorStates.discarded");
    case "retryable":
      return t("monitor.queueSummary.errorStates.retryable");
    default:
      return t("monitor.queueSummary.errorStates.unknown");
  }
}

/** The product's name for a queue it knows; other queue names stay the Server's. */
export function queueCopy(name: string): { name: string; description: string } | undefined {
  return name === "catalog_macro" ? { name: t("monitor.queueSummary.queues.catalog_macro.name"), description: t("monitor.queueSummary.queues.catalog_macro.description") } : undefined;
}

export type QueueStatus = "needsAttention" | "working" | "pendingWork" | "settled" | "idle";
export function queueStatus(queue: Partial<QueueSummary>): QueueStatus {
  if ((queue.attention_jobs ?? 0) > 0) return "needsAttention";
  if ((queue.remaining_jobs ?? 0) > 0) return (queue.running_jobs ?? 0) > 0 ? "working" : "pendingWork";
  if ((queue.total_jobs ?? 0) > 0) return "settled";
  return "idle";
}

/** Operator-only: copied into a report verbatim, so not localized. */
export function buildDiagnosticText(queueName: string, sample: Partial<QueueErrorSample>): string {
  return [
    `queue=${queueName}`,
    `job_id=${sample.job_id ?? ""}`,
    `kind=${sample.kind ?? ""}`,
    `state=${sample.state ?? ""}`,
    `attempt=${sample.attempt ?? 0}/${sample.max_attempts ?? 0}`,
    `created_at=${sample.created_at ?? ""}`,
    `scheduled_at=${sample.scheduled_at ?? ""}`,
    `attempted_at=${sample.attempted_at ?? ""}`,
    `finalized_at=${sample.finalized_at ?? ""}`,
    "",
    sample.last_error ?? "",
  ].join("\n");
}

export function formatDuration(ms?: number | null): string | null {
  if (ms == null) return null;
  if (ms < 1000) return `${Math.round(ms)}ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(ms < 10_000 ? 1 : 0)}s`;
  if (ms < 3_600_000) return `${(ms / 60_000).toFixed(ms < 600_000 ? 1 : 0)}m`;
  return `${(ms / 3_600_000).toFixed(1)}h`;
}
