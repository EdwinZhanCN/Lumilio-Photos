// web/'s Studio ToolRail: the tools as icons with tooltips, Info at the far
// end. The selected tool carries the accent marker on its leading edge;
// everything else on the rail is neutral. `rail` is the vertical bar on the
// left edge; `row` the bottom row on narrow screens.
import { View } from "nsh";
import { t } from "nsh/i18n";
import { Icon, IconButton, type IconName } from "lumilio-ui";

export type EditorTab = "develop" | "crop" | "frame" | "text";
/** What the docked panel can show: a tool's properties, or the asset's facts. */
export type PanelView = EditorTab | "info";

const TOOLS: { id: PanelView; icon: IconName }[] = [
  { id: "develop", icon: "lucide/sliders-horizontal" },
  { id: "crop", icon: "lucide/crop" },
  { id: "frame", icon: "lucide/frame" },
  { id: "text", icon: "lucide/type" },
];
const INFO: { id: PanelView; icon: IconName } = { id: "info", icon: "lucide/info" };

/** Spelled out so each key is a literal `t()` call. */
export function viewLabel(view: PanelView): string {
  switch (view) {
    case "crop":
      return t("studio.tab.crop");
    case "frame":
      return t("studio.tab.frame");
    case "text":
      return t("studio.tab.text");
    case "info":
      return t("studio.panel.info");
    default:
      return t("studio.tab.develop");
  }
}

export function ToolRail(props: { active: PanelView | null; onSelect: (view: PanelView) => void; orientation: "rail" | "row" }) {
  const vertical = () => props.orientation === "rail";
  const item = (tool: { id: PanelView; icon: IconName }) => (
    <View class="relative">
      <IconButton label={viewLabel(tool.id)} icon={<Icon name={tool.icon} />} pressed={props.active === tool.id} onPress={() => props.onSelect(tool.id)} />
      <If when={props.active === tool.id}>
        <View
          accessibilityElementsHidden
          class="rounded-full bg-accent"
          style={vertical() ? { position: "absolute", left: -8, top: 6, bottom: 6, width: 2 } : { position: "absolute", top: -6, left: 6, right: 6, height: 2 }}
        />
      </If>
    </View>
  );
  return (
    <View
      web={{ element: "nav" }}
      accessibilityLabel={t("studio.tools")}
      class={vertical() ? "flex-1 w-12 items-center gap-1 border-r border-border bg-bg px-2 py-2" : "h-12 flex-row items-center justify-around border-t border-border bg-bg px-2"}
    >
      {TOOLS.map(item)}
      <If when={vertical()}>
        <View class="flex-1" />
      </If>
      {item(INFO)}
    </View>
  );
}
