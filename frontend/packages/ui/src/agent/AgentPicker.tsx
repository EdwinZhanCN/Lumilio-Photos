// Shared `/` mode and `@` mention listbox for AgentIsland and AgentComposer
// (mirrors web/src/ui/agent/AgentPicker.tsx). Built on Scroll + BaseButton
// so the prompt keeps keyboard focus as the suggestions change.
import { Button as BaseButton } from "nsh/base";
import { Scroll, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { LabelText } from "../index";

const focusRing = "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";

export interface AgentPickerItem {
  id: string;
  title: string;
  subtitle?: string;
  trailing?: JSX.Element;
  selected?: boolean;
}

export interface AgentPickerProps {
  label: string;
  items: AgentPickerItem[];
  activeIndex: number;
  empty: string;
  onHover: (index: number) => void;
  onPick: (index: number) => void;
  footer?: JSX.Element;
  maxHeight?: number;
}

export function AgentPicker(props: AgentPickerProps) {
  return (
    <View class="min-h-0 flex-1">
      <Scroll
        class="min-h-0 flex-1"
        style={props.maxHeight !== undefined ? { maxHeight: props.maxHeight } : undefined}
      >
        <View role="listbox" accessibilityLabel={props.label} class="gap-0.5 p-2">
          <LabelText class="px-2 pb-1">{props.label}</LabelText>
          <If
            when={props.items.length > 0}
            else={<Text class="px-2 py-6 text-xs text-fg-muted">{props.empty}</Text>}
          >
            <Each of={props.items} key={(item) => item.id}>
              {(item, index) => (
                <BaseButton
                  role="option"
                  accessibilityLabel={item().title}
                  selected={index() === props.activeIndex}
                  onMouseEnter={() => {
                    if (index() !== props.activeIndex) props.onHover(index());
                  }}
                  onPress={() => props.onPick(index())}
                  class={`flex-row items-center justify-between gap-2 rounded-md px-2.5 py-1.5 transition-colors duration-100 hover:bg-hover active:bg-active ${index() === props.activeIndex ? "bg-hover" : ""} ${focusRing}`}
                >
                  <View class="min-w-0 flex-1">
                    <Text
                      class={`truncate text-sm font-medium ${item().selected ? "text-accent-text" : "text-fg"}`}
                    >
                      {item().title}
                    </Text>
                    <If when={Boolean(item().subtitle)}>
                      <Text class="truncate text-xs text-fg-muted">
                        {item().subtitle!}
                      </Text>
                    </If>
                  </View>
                  {item().trailing ?? null}
                </BaseButton>
              )}
            </Each>
          </If>
        </View>
      </Scroll>
      {props.footer ?? null}
    </View>
  );
}
