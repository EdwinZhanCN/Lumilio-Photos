import type { ComponentType } from "react";
import type { components } from "@/lib/http-commons/schema";

export type AgentPinDTO = components["schemas"]["dto.AgentPinDTO"];
export type AgentRefFacetsDTO = components["schemas"]["dto.AgentRefFacetsDTO"];

/** Where a widget's assets hydrate from: a session ref (chat) or a durable
 * pin (the Pins tab). View bodies never receive asset data directly — they fetch it
 * themselves through the hydration hooks (useWidgetData / useWidgetAssets). */
export type WidgetSource =
  | { kind: "ref"; refId: string; threadId: string }
  | { kind: "pin"; pinId: string };

/** Whether a pinned set keeps replaying its query (live) or is a fixed
 * snapshot (frozen). Inline chat results are treated as live. */
export type WidgetMode = "live" | "frozen";

/** Per-view loading/error/empty state, resolved once by the tile shell and
 * shared across every view body. */
export type WidgetState = "ready" | "loading" | "error" | "empty";

/** The normalized data every View receives — the handoff's WidgetData. Sourced
 * from the ref/pin facet APIs by useWidgetData; identical shape for chat refs
 * and board pins so views are source-agnostic. */
export interface WidgetData {
  /** Total members of the underlying set, as captured when pinned/shown. */
  count: number;
  title?: string;
  mode: WidgetMode;
  /** Live mode only: the current replayed count. delta = max(0, liveCount - count). */
  liveCount?: number;
  facets?: AgentRefFacetsDTO;
  state: WidgetState;
}

/** `+N` growth a live set has accrued since it was pinned. */
export function widgetDelta(data: Pick<WidgetData, "mode" | "count" | "liveCount">): number {
  if (data.mode !== "live" || data.liveCount == null) return 0;
  return Math.max(0, data.liveCount - data.count);
}

/** Props a pure View body renders from. The card owns chrome and state gating;
 * the body only paints the "ready" presentation into a fixed-height area. */
export interface ViewBodyProps {
  data: WidgetData;
  source: WidgetSource;
}

/** A view registration. Adding a view = registering one of these; the view
 * menu, chat results, the pin flow and the Pins tab all render through the
 * registry. A "widget" is just the currently selected view over a pinned ref. */
export interface WidgetDefinition {
  type: string;
  /** Pure presentational body for the "ready" state. */
  View: ComponentType<ViewBodyProps>;
}
