// Copied from web/src/features/monitor/model/lumenStatus.ts (contract 1).
import type { LumenFacts } from "./types";

/**
 * Which true sentence the foot of the map says. The page turns the kind into
 * copy; deciding the kind from real coverage and node state lives here so it
 * can be tested without a render.
 */
export type LumenStatusKind =
  | "loading"
  | "error"
  | "allUnderstood"
  | "noNode"
  | "empty"
  | "noSemantic"
  | "reading"
  | "progress";

export interface LumenStatus {
  kind: LumenStatusKind;
  /** Assets Image Semantic Analysis has read (photos and videos). */
  understood: number;
  /** Assets Image Semantic Analysis applies to. */
  total: number;
  /** `attention` while a connected node is unavailable or incompatible, `busy` while reading. */
  tone: "ok" | "busy" | "attention";
}

export function lumenStatus(facts: LumenFacts): LumenStatus {
  const semantic = facts.coverage.items.filter(
    (item) => item.capability === "semantic" || item.capability === "video_semantic",
  );
  const understood = semantic.reduce((sum, item) => sum + item.understood, 0);
  const total = semantic.reduce((sum, item) => sum + item.total, 0);
  const result = (kind: LumenStatusKind, tone: LumenStatus["tone"] = "ok"): LumenStatus => ({
    kind,
    understood,
    total,
    tone,
  });

  if (facts.coverage.status === "error") return result("error", "attention");
  if (facts.coverage.status === "loading") return result("loading");

  if (total > 0 && understood >= total) return result("allUnderstood");

  if (facts.nodes.status === "ready") {
    const connected = facts.nodes.items.filter((node) => node.verdict === "active");
    if (connected.length === 0) return result("noNode");
    if (total === 0) return result("empty");
    const readsImages = connected.some(
      (node) =>
        node.capabilities.includes("semantic") || node.capabilities.includes("video_semantic"),
    );
    if (!readsImages) return result("noSemantic", "attention");
    return result("reading", "busy");
  }

  if (facts.nodes.status === "error") return result("progress");
  return result("loading");
}
