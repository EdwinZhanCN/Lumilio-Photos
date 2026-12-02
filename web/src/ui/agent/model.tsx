import { Ban, Brain, Check, Images, ShieldAlert, TriangleAlert, Wrench, X } from "lucide-react";
import { Spinner } from "../button";
import { cx } from "../cx";
import { Icon } from "../icon";

/** What the island is doing: a search field, an idle prompt, a run, a pause, a result. */
export type IslandPhase = "search" | "agent" | "running" | "approval" | "done";
export type TraceKind = "think" | "tool" | "result" | "approval" | "answer";
export type TraceStatus =
  | "running"
  | "done"
  | "warning"
  | "failed"
  | "pending"
  | "committed"
  | "rejected"
  | "stopped";
export type TraceView = "detail" | "list";

/** One `/` mode: it constrains the next turn, it is never a template. */
export interface AgentModeOption {
  id: string;
  label: string;
  description: string;
}

/** One `@` candidate. `kind` is the entity type; `kindLabel` is how it reads. */
export interface IslandMention {
  id: string;
  kind: string;
  kindLabel?: string;
  label: string;
}

/** One piece of context the next turn carries (a selection, the viewed asset). */
export interface AgentContextItem {
  id: string;
  label: string;
}

/**
 * One step of a run as both agent surfaces draw it. `body` is plain text; a
 * surface that renders rich text passes its own renderer.
 */
export interface IslandTraceBlock {
  id: string;
  kind: TraceKind;
  label: string;
  meta?: string;
  status: TraceStatus;
  body: string;
  params?: { key: string; value: string }[];
  approval?: {
    title: string;
    detail: string;
    confirmLabel: string;
  };
}

/** A key that changes exactly when `traceIcon` would draw something else. */
export function traceIconKey(block: IslandTraceBlock | null, accent = false): string {
  if (!block || block.status === "running") return "spin";
  return `${block.kind}:${block.status}:${accent ? 1 : 0}`;
}

export function traceIcon(block: IslandTraceBlock | null, accent = false) {
  if (!block || block.status === "running") return <Spinner size={12} label={null} />;
  if (block.status === "stopped") return <Ban className="size-3.5 shrink-0 text-fg-subtle" />;
  if (block.status === "failed") return <X className="size-3.5 shrink-0 text-danger" />;
  if (block.status === "warning") {
    return <TriangleAlert className="size-3.5 shrink-0 text-warning" />;
  }
  const tone = accent ? "text-accent-text" : "text-fg-muted";
  switch (block.kind) {
    case "think":
      return <Brain className={cx("size-3.5 shrink-0", tone)} />;
    case "tool":
      return <Wrench className={cx("size-3.5 shrink-0", tone)} />;
    case "result":
      return <Images className={cx("size-3.5 shrink-0", tone)} />;
    case "approval":
      if (block.status === "committed") return <Check className="size-3.5 shrink-0 text-success" />;
      if (block.status === "rejected") return <X className="size-3.5 shrink-0 text-fg-muted" />;
      return <ShieldAlert className="size-3.5 shrink-0 text-warning" />;
    case "answer":
      return <Icon name="assistant" size={16} className={cx("shrink-0", tone)} />;
  }
}
