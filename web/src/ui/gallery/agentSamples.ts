import type { AgentModeOption, IslandMention, IslandTraceBlock } from "../agent";

export const SAMPLE_MODES: AgentModeOption[] = [
  { id: "curate", label: "Curate", description: "Pick top frames and collapse bursts" },
  { id: "organize", label: "Organize", description: "Group, tag, and create albums" },
  { id: "analyze", label: "Analyze", description: "Inspect gear habits and trends" },
  { id: "review", label: "Review", description: "Build a narrative timeline review" },
];

export const SAMPLE_MENTIONS: IslandMention[] = [
  { id: "person:1", kind: "person", kindLabel: "Person", label: "Ada" },
  { id: "person:2", kind: "person", kindLabel: "Person", label: "Kenji" },
  { id: "album:1", kind: "album", kindLabel: "Album", label: "Kyoto 2026" },
  { id: "pin:1", kind: "pin", kindLabel: "Pin", label: "Top 35mm Picks" },
  { id: "camera:1", kind: "camera", kindLabel: "Camera", label: "Nikon Z8" },
  { id: "lens:1", kind: "lens", kindLabel: "Lens", label: "NIKKOR Z 35mm f/1.8 S" },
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
    label: "filter_assets",
    meta: "42",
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
    label: "dedupe",
    meta: "8",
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
    label: "answer",
    meta: "8 picks",
    status: "done",
    body: "Selected 8 Kyoto autumn frames without burst duplicates and projected them onto the wall. Top frames include Tofukuji Maple Canopy (8.1) and Kamo River Dusk (7.9).",
  },
];

export const SAMPLE_APPROVAL: IslandTraceBlock = {
  id: "tr-approval",
  kind: "approval",
  label: "create_album",
  meta: "8",
  status: "pending",
  body: "Create album from the 8 frames currently displayed on the wall.",
  approval: {
    title: "Create album “Kyoto Autumn Picks”?",
    detail: "Adds 8 verified assets to a new album. Reversible.",
    confirmLabel: "Confirm",
  },
};

/** The same steps as the panel lists them: the summary is the row, the rest opens. */
export const SAMPLE_STEPS: IslandTraceBlock[] = [
  {
    id: "st-filter",
    kind: "tool",
    label: "Found 42 assets from Kyoto in November",
    meta: "42",
    status: "done",
    body: "",
    params: [
      { key: "place", value: "Kyoto" },
      { key: "date_from", value: "2026-11-01" },
    ],
  },
  {
    id: "st-dedupe",
    kind: "tool",
    label: "Kept the best frame of each burst",
    meta: "8",
    status: "done",
    body: "",
  },
  {
    id: "st-empty",
    kind: "tool",
    label: "No matching assets",
    status: "warning",
    body: "Nothing tagged “maple” in this range. Try a wider date.",
  },
  {
    id: "st-show",
    kind: "result",
    label: "Kyoto autumn picks",
    meta: "8",
    status: "done",
    body: "",
  },
];
