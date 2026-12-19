// Shared model and trace-step icons for the Agent Island and Agent Panel
// (mirrors web/src/ui/agent/model.tsx).
import { View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { Icon, Spinner } from "../index";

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

export function traceIcon(block: IslandTraceBlock | null, accent = false, busyLabel = "Working"): JSX.Element {
  if (!block || block.status === "running") return <Spinner size={12} label={busyLabel} />;
  if (block.status === "stopped") {
    return (
      <View class="text-fg-subtle">
        <Icon name="lucide/ban" size={14} />
      </View>
    );
  }
  if (block.status === "failed") {
    return (
      <View class="text-danger">
        <Icon name="lucide/x" size={14} />
      </View>
    );
  }
  if (block.status === "warning") {
    return (
      <View class="text-warning">
        <Icon name="lucide/triangle-alert" size={14} />
      </View>
    );
  }
  const tone = accent ? "text-accent-text" : "text-fg-muted";
  switch (block.kind) {
    case "think":
      return (
        <View class={tone}>
          <Icon name="lucide/brain" size={14} />
        </View>
      );
    case "tool":
      return (
        <View class={tone}>
          <Icon name="lucide/wrench" size={14} />
        </View>
      );
    case "result":
      return (
        <View class={tone}>
          <Icon name="lucide/images" size={14} />
        </View>
      );
    case "approval":
      if (block.status === "committed") {
        return (
          <View class="text-success">
            <Icon name="lucide/check" size={14} />
          </View>
        );
      }
      if (block.status === "rejected") {
        return (
          <View class="text-fg-muted">
            <Icon name="lucide/x" size={14} />
          </View>
        );
      }
      return (
        <View class="text-warning">
          <Icon name="lucide/shield-alert" size={14} />
        </View>
      );
    case "answer":
      return (
        <View class={tone}>
          <Icon name="ai" size={16} />
        </View>
      );
  }
}
