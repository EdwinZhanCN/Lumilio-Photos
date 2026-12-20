// Shared `/` mode and `@` mention listbox for AgentIsland and AgentComposer
// (mirrors web/src/ui/agent/AgentPicker.tsx). Built on Scroll + BaseButton
// so the prompt keeps keyboard focus as the suggestions change.
import { Button as BaseButton } from "nsh/base";
import { Scroll, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { LabelText } from "../index";
import { motion } from "../motion";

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
  /**
   * With a height, the picker is as tall as its rows up to it (the composer's,
   * in a column sized by its content); without one it fills the height its
   * host gives it (the island's body).
   */
  maxHeight?: number;
}

export function AgentPicker(props: AgentPickerProps) {
  // `flex-1` in a column whose height comes from its content resolves to no
  // height at all: the rows would overflow a zero-height scroll view, drawn
  // under the field and out of reach of the pointer.
  const fill = () => props.maxHeight === undefined;
  return (
    <View class={fill() ? "min-h-0 flex-1" : "min-h-0"}>
      <Scroll
        class={fill() ? "min-h-0 flex-1" : "min-h-0"}
        style={props.maxHeight === undefined ? undefined : { maxHeight: props.maxHeight }}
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
                  class={`flex-row items-center justify-between gap-2 rounded-md px-2.5 py-1.5 ${motion.colorsFast} hover:bg-hover active:bg-active selected:bg-hover ${focusRing}`}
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
