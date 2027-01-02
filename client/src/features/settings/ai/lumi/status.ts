import type { LumenCapability, LumenFacts } from "./types";

/**
 * Which true sentence opens Settings → AI. The page turns the kind into copy;
 * deciding it from the switch, the coverage and the nodes lives here, so it is
 * tested without a render.
 */
export type LumiStatusKind = "loading" | "error" | "allUnderstood" | "off" | "noNode" | "empty" | "waiting" | "reading" | "progress";

export interface LumiStatus {
  kind: LumiStatusKind;
  /** Assets Image Semantic Analysis has read, of those it is turned on for. */
  understood: number;
  /** Assets Image Semantic Analysis is turned on for; the photos while it is off. */
  total: number;
  /** Assets that wait for a node. */
  waiting: number;
  /** `attention` while assets wait for a node, `busy` while reading. */
  tone: "ok" | "busy" | "attention";
}

/** `on`: the capabilities turned on; videos count only while theirs is. Null until the switches are read. */
export function lumiStatus(facts: LumenFacts, on: readonly LumenCapability[] | null): LumiStatus {
  const semantic = facts.coverage.items.filter((item) => item.capability === "semantic" || (item.capability === "video_semantic" && on?.includes("video_semantic")));
  const understood = semantic.reduce((sum, item) => sum + item.understood, 0);
  const total = semantic.reduce((sum, item) => sum + item.total, 0);
  const { queued, waiting } = facts.coverage;
  const result = (kind: LumiStatusKind, tone: LumiStatus["tone"] = "ok"): LumiStatus => ({ kind, understood, total, waiting, tone });

  if (facts.coverage.status === "error") return result("error", "attention");
  if (facts.coverage.status === "loading" || !on) return result("loading");

  // The Server says which assets wait: it reads each whole, once nodes offer all of it.
  if (waiting > 0) return result("waiting", "attention");
  if (total > 0 && understood >= total) return result("allUnderstood");
  if (total > 0 && !on.includes("semantic")) return result("off");
  if (facts.nodes.status === "loading") return result("loading");
  if (facts.nodes.status === "error") return result("progress");
  if (total === 0) return result(facts.nodes.items.every((node) => node.verdict !== "active") ? "noNode" : "empty");
  return queued > 0 ? result("reading", "busy") : result("progress");
}
