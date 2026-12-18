// Removable mode, mention, and context chips shared by AgentIsland and
// AgentComposer (mirrors web/src/ui/agent/FoldChips.tsx).
import { Button as BaseButton } from "nsh/base";
import { Text, View } from "nsh";
import { Icon } from "../index";
import { motion } from "../motion";

const focusRing = "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";

export interface FoldChipItem {
  key: string;
  label: string;
  /** The mode chip reads stronger than mentions and context. */
  strong?: boolean;
  removeLabel: string;
  onRemove: () => void;
}

export function FoldChips(props: { items: FoldChipItem[] }) {
  return (
    <Each of={props.items} key={(item) => item.key}>
      {(item) => (
        <BaseButton
          accessibilityLabel={item().removeLabel}
          tooltip={<Text>{item().removeLabel}</Text>}
          onPress={() => item().onRemove()}
          class={`h-6 shrink-0 flex-row items-center gap-1 rounded-full border bg-bg-sunken px-2 ${motion.colors} hover:bg-hover active:bg-active ${item().strong ? "border-border-strong" : "border-border"} ${focusRing}`}
        >
          <Text
            class={`max-w-32 truncate text-xs text-fg ${item().strong ? "font-medium" : ""}`}
          >
            {item().label}
          </Text>
          <View class="text-fg-subtle">
            <Icon name="lucide/x" size={12} />
          </View>
        </BaseButton>
      )}
    </Each>
  );
}
