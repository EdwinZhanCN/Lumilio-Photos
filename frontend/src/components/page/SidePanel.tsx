// A panel docked to the right edge of a Workbench (mirrors web/src/components/page/SidePanel.tsx):
// a spec strip and definition lists live here.
import { Scroll, Text, View, windowSize } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import { Icon, IconButton } from "lumilio-ui";

export interface SidePanelProps {
  stacked?: boolean;
  title?: string;
  onClose?: () => void;
  /** 360 px for properties, 240 px for a facts column. */
  width?: 240 | 320 | 360 | 400;
  /** Drawn for a `black` Workbench. */
  onMedia?: boolean;
  /** Controls beside the title. */
  actions?: JSX.Element;
  children?: JSX.Element;
  label?: string;
}

export function SidePanel(props: SidePanelProps) {
  const width = () => props.width ?? 360;
  const onMedia = () => Boolean(props.onMedia);

  return (
    <View
      web={{ element: "aside" }}
      accessibilityLabel={props.label ?? props.title}
      class={`min-h-0 shrink-0 ${props.stacked ? "border-t" : "border-l"} ${
        onMedia()
          ? "border-on-media-border bg-media-panel text-on-media"
          : "border-border bg-bg text-fg"
      }`}
      style={props.stacked ? { height: Math.round(windowSize().height * 0.45) } : { width: width() }}
    >
      <If when={Boolean(props.title || props.onClose || props.actions)}>
        <View class="h-12 shrink-0 flex-row items-center gap-2 px-4">
          <Text
            role="header"
            accessibilityLevel={2}
            class={`min-w-0 flex-1 truncate text-base font-semibold ${onMedia() ? "text-on-media" : "text-fg"}`}
          >
            {props.title ?? ""}
          </Text>
          {props.actions ?? null}
          <If when={Boolean(props.onClose)}>
            <IconButton
              label={t("common.close")}
              icon={<Icon name="lucide/x" size={16} />}
              size="sm"
              onMedia={onMedia()}
              onPress={() => props.onClose?.()}
            />
          </If>
        </View>
      </If>
      <Scroll class="min-h-0 flex-1">
        <View class="gap-4 px-4 pb-4">{props.children}</View>
      </Scroll>
    </View>
  );
}
