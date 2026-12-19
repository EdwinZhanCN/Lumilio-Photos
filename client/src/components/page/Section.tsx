// A Ledger section (mirrors web/src/components/page/Section.tsx):
// its label and one-sentence description in a 240 px left column on wide
// screens, stacked above its content on narrow ones.
import { computed, Text, View, windowSize } from "nsh";
import type { JSX } from "nsh/jsx-runtime";

export interface SectionProps {
  label: string;
  /** One sentence that says what the section is. */
  description?: string;
  /** A quiet control that belongs to the whole section, under the description. */
  action?: JSX.Element;
  children?: JSX.Element;
}

export function Section(props: SectionProps) {
  // web/'s `lg:grid-cols-[240px_minmax(0,1fr)]`: two columns from a 1024 px
  // window up, whatever the rails beside the page take.
  const wide = computed(() => windowSize().width >= 1024);

  return (
    <View
      role="group"
      accessibilityLabel={props.label}
      class={wide() ? "flex-row items-start gap-8" : "gap-2"}
    >
      <View testID="ledger-section-lead" class={wide() ? "w-60 shrink-0 gap-0.5" : "gap-0.5"}>
        <Text role="header" accessibilityLevel={2} class="text-sm font-medium text-fg">
          {props.label}
        </Text>
        <If when={Boolean(props.description)}>
          <Text class="text-xs text-fg-muted">{props.description!}</Text>
        </If>
        <If when={Boolean(props.action)}>
          <View class="pt-2">{props.action}</View>
        </If>
      </View>
      <View class="min-w-0 flex-1 gap-3">{props.children}</View>
    </View>
  );
}
