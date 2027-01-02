import type { LumenFacts } from "./types";

/**
 * Which true sentence opens Settings → AI. The page turns the kind into copy;
 * deciding it from the switch, the coverage and the nodes lives here, so it is
 * tested without a render.
 */
export type LumiStatusKind = "loading" | "error" | "allUnderstood" | "off" | "noNode" | "empty" | "waiting" | "reading" | "progress";

export interface LumiStatus {
  kind: LumiStatusKind;
  /** Assets Image Semantic Analysis has read (photos and videos). */
  understood: number;
  /** Assets Image Semantic Analysis applies to. */
  total: number;
  /** `attention` while assets wait and no connected node can read them, `busy` while reading. */
  tone: "ok" | "busy" | "attention";
}

/** `on`: whether Image Semantic Analysis is turned on. */
export function lumiStatus(facts: LumenFacts, on: boolean): LumiStatus {
  const semantic = facts.coverage.items.filter((item) => item.capability === "semantic" || item.capability === "video_semantic");
  const understood = semantic.reduce((sum, item) => sum + item.understood, 0);
  const total = semantic.reduce((sum, item) => sum + item.total, 0);
  const result = (kind: LumiStatusKind, tone: LumiStatus["tone"] = "ok"): LumiStatus => ({ kind, understood, total, tone });

  if (facts.coverage.status === "error") return result("error", "attention");
  if (facts.coverage.status === "loading") return result("loading");
  if (total > 0 && understood >= total) return result("allUnderstood");
  if (total > 0 && !on) return result("off");
  if (facts.nodes.status === "error") return result("progress");
  if (facts.nodes.status === "loading") return result("loading");

  const connected = facts.nodes.items.filter((node) => node.verdict === "active");
  if (total === 0) return result(connected.length === 0 ? "noNode" : "empty");
  return connected.some((node) => node.capabilities.includes("semantic")) ? result("reading", "busy") : result("waiting", "attention");
}
