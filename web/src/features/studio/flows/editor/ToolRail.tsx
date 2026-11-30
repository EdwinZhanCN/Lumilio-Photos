import React from "react";
import type { TFunction } from "i18next";
import { Crop, Frame, Info, SlidersHorizontal, Type, type LucideIcon } from "lucide-react";
import { cx, IconButton, Tooltip } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import type { PanelView } from "./EditorPanel";

type Tool = { id: PanelView; icon: LucideIcon };

const TOOLS: Tool[] = [
  { id: "develop", icon: SlidersHorizontal },
  { id: "crop", icon: Crop },
  { id: "frame", icon: Frame },
  { id: "text", icon: Type },
];
const INFO: Tool = { id: "info", icon: Info };

/** Spelled out so the i18n extractor can see the keys; it cannot read a computed one. */
export function viewLabel(t: TFunction, view: PanelView): string {
  switch (view) {
    case "crop":
      return t("studio.tab.crop", { defaultValue: "Crop" });
    case "frame":
      return t("studio.tab.frame", { defaultValue: "Frame" });
    case "text":
      return t("studio.tab.text", { defaultValue: "Text" });
    case "info":
      return t("studio.panel.info", { defaultValue: "Info" });
    default:
      return t("studio.tab.develop", { defaultValue: "Develop" });
  }
}

type ToolRailProps = {
  /** The tool or view the panel shows, or null when the panel is closed. */
  active: PanelView | null;
  onSelect: (view: PanelView) => void;
  /** `rail` is the vertical bar on the left edge; `row` is the bottom row on narrow screens. */
  orientation: "rail" | "row";
};

/**
 * The tools as icons with tooltips. The selected tool carries the accent
 * marker on its leading edge; everything else on the rail is neutral.
 */
export function ToolRail({ active, onSelect, orientation }: ToolRailProps): React.JSX.Element {
  const { t } = useI18n();
  const vertical = orientation === "rail";

  const item = ({ id, icon: Icon }: Tool) => {
    const selected = active === id;
    const label = viewLabel(t, id);
    return (
      <div key={id} className="relative">
        <Tooltip content={label} side={vertical ? "right" : "top"}>
          <IconButton
            onMedia
            tooltip={false}
            label={label}
            icon={<Icon />}
            pressed={selected}
            onClick={() => onSelect(id)}
          />
        </Tooltip>
        {selected ? (
          <span
            aria-hidden
            className={cx(
              "absolute rounded-full bg-accent",
              vertical ? "inset-y-1.5 -left-2 w-0.5" : "inset-x-1.5 -top-1.5 h-0.5",
            )}
          />
        ) : null}
      </div>
    );
  };

  return (
    <nav
      aria-label={t("studio.tools", { defaultValue: "Tools" })}
      className={cx(
        "flex bg-media-panel text-on-media",
        vertical
          ? "h-full w-12 flex-col items-center gap-1 border-r border-on-media-border px-2 py-2"
          : "h-12 items-center justify-around border-t border-on-media-border px-2",
      )}
    >
      {TOOLS.map(item)}
      {vertical ? <span className="flex-1" aria-hidden /> : null}
      {item(INFO)}
    </nav>
  );
}
