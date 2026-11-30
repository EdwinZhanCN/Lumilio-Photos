import { CoverView } from "./views/CoverView";
import { StatView } from "./views/StatView";
import { TimelineView } from "./views/TimelineView";
import { MosaicView } from "./views/MosaicView";
import type { WidgetDefinition } from "./types";

/** Widget registry: extending the system = adding one WidgetDefinition here
 * (plus a backend widget type string). Unknown types degrade to a hint. Every
 * registration is also a selectable view in the card's menu. */
const registry = new Map<string, WidgetDefinition>();

export function registerWidget(definition: WidgetDefinition) {
  registry.set(definition.type, definition);
}

export function getWidget(type: string): WidgetDefinition | undefined {
  return registry.get(type);
}

export function listWidgets(): WidgetDefinition[] {
  return Array.from(registry.values());
}

registerWidget({ type: "cover_card", View: CoverView });
registerWidget({ type: "number_card", View: StatView });
registerWidget({ type: "spark_card", View: TimelineView });
registerWidget({ type: "mosaic_card", View: MosaicView });
