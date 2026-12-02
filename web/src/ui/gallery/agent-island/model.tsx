import { Ban, Brain, Check, ShieldAlert, Wrench, X } from "lucide-react";
import { Icon, Spinner, cx } from "../..";

export type IslandPhase = "search" | "agent" | "running" | "approval" | "done";
export type AgentModeId = "curate" | "organize" | "analyze" | "review";
export type MentionKind = "person" | "album" | "pin" | "camera" | "lens";
export type TraceKind = "think" | "tool" | "approval" | "answer";
export type TraceStatus = "running" | "done" | "pending" | "committed" | "rejected" | "stopped";
export type TraceView = "detail" | "list";

export interface IslandMention {
  id: string;
  kind: MentionKind;
  label: string;
}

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

export interface IslandModeOption {
  id: AgentModeId;
  label: string;
  description: string;
}

export const ISLAND_MODES: IslandModeOption[] = [
  { id: "curate", label: "Curate", description: "Pick top frames and collapse bursts" },
  { id: "organize", label: "Organize", description: "Group, tag, and create albums" },
  { id: "analyze", label: "Analyze", description: "Inspect gear habits and trends" },
  { id: "review", label: "Review", description: "Build a narrative timeline review" },
];

export const ISLAND_MENTIONS: IslandMention[] = [
  { id: "p-1", kind: "person", label: "Ada" },
  { id: "p-2", kind: "person", label: "Kenji" },
  { id: "a-1", kind: "album", label: "Kyoto 2026" },
  { id: "pin-1", kind: "pin", label: "Top 35mm Picks" },
  { id: "c-1", kind: "camera", label: "Nikon Z8" },
  { id: "l-1", kind: "lens", label: "NIKKOR Z 35mm f/1.8 S" },
];

export const SAMPLE_TRACE: IslandTraceBlock[] = [
  {
    id: "tr-think",
    kind: "think",
    label: "think",
    meta: "plan",
    status: "done",
    body: "Scope Kyoto autumn photos, rank by SigLIP aesthetic score, collapse burst duplicates, and project the final set onto the wall.",
  },
  {
    id: "tr-filter",
    kind: "tool",
    label: "tool use",
    meta: "filter_assets 42",
    status: "done",
    body: "Matched 42 logical media items captured in Kyoto during November 2026.",
    params: [
      { key: "place", value: "Kyoto" },
      { key: "date_from", value: "2026-11-01" },
    ],
  },
  {
    id: "tr-dedupe",
    kind: "tool",
    label: "tool use",
    meta: "dedupe 8",
    status: "done",
    body: "Sorted by aesthetic score descending and kept the strongest frame from each burst cluster.",
    params: [
      { key: "by", value: "quality" },
      { key: "keep_per_cluster", value: "1" },
    ],
  },
  {
    id: "tr-last",
    kind: "answer",
    label: "last trace",
    meta: "8 picks",
    status: "done",
    body: "Selected 8 Kyoto autumn frames without burst duplicates and projected them onto the wall. Top frames include Tofukuji Maple Canopy (8.1) and Kamo River Dusk (7.9).",
  },
];

export const SAMPLE_APPROVAL: IslandTraceBlock = {
  id: "tr-approval",
  kind: "approval",
  label: "approval",
  meta: "create_album",
  status: "pending",
  body: "Create album from the 8 frames currently displayed on the wall.",
  approval: {
    title: "Create album “Kyoto Autumn Picks”?",
    detail: "Adds 8 verified assets to a new album. Reversible.",
    confirmLabel: "Approve",
  },
};

/** A key that changes exactly when `traceIcon` would draw something else. */
export function traceIconKey(block: IslandTraceBlock | null, accent = false): string {
  if (!block || block.status === "running") return "spin";
  return `${block.kind}:${block.status}:${accent ? 1 : 0}`;
}

export function traceIcon(block: IslandTraceBlock | null, accent = false) {
  if (!block || block.status === "running") return <Spinner size={12} label={null} />;
  if (block.status === "stopped") return <Ban className="size-3.5 shrink-0 text-fg-subtle" />;
  const tone = accent ? "text-accent-text" : "text-fg-muted";
  switch (block.kind) {
    case "think":
      return <Brain className={cx("size-3.5 shrink-0", tone)} />;
    case "tool":
      return <Wrench className={cx("size-3.5 shrink-0", tone)} />;
    case "approval":
      if (block.status === "committed") return <Check className="size-3.5 shrink-0 text-success" />;
      if (block.status === "rejected") return <X className="size-3.5 shrink-0 text-fg-muted" />;
      return <ShieldAlert className="size-3.5 shrink-0 text-warning" />;
    case "answer":
      return <Icon name="assistant" size={16} className={cx("shrink-0", tone)} />;
  }
}
