// The one header row of a page (mirrors web/src/components/page/PageHeader.tsx):
// title in page type (20 px semibold), optional muted count, optional one line
// of facts, actions on the right. No icon beside the title.
import { Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { Heading, LabelText } from "lumilio-ui";

export interface PageHeaderProps {
  /** The page title, in `page` type. No icon: the navigation already shows it. */
  title: string;
  /** The title is a name (an album, a tag, a track), not the app's own words. */
  named?: boolean;
  /** A count that belongs to the title: the number after it, muted. */
  count?: number;
  /** Optional one line of facts under the title. */
  facts?: string | JSX.Element;
  /** An archive label above the title ("Music Album"). */
  eyebrow?: string;
  /** A picture beside the title; only a person's circle and a Music Album's artwork use it. */
  leading?: JSX.Element;
  /** Controls on the right; the primary is rightmost. */
  actions?: JSX.Element;
}

export function PageHeader(props: PageHeaderProps) {
  return (
    <View web={{ element: "header" }} class="min-w-0 flex-row flex-wrap items-end gap-x-3 gap-y-2">
      <If when={Boolean(props.leading)}>
        <View class="shrink-0">{props.leading}</View>
      </If>
      <View class="min-w-40 flex-1 gap-0.5">
        <If when={Boolean(props.eyebrow)}>
          <LabelText>{props.eyebrow!}</LabelText>
        </If>
        <View class="min-w-0 flex-row items-baseline gap-2">
          <Heading level={1} named={props.named}>
            {props.title}
          </Heading>
          <If when={props.count !== undefined}>
            <Text class="shrink-0 tabular-nums text-sm text-fg-muted">{props.count!.toLocaleString()}</Text>
          </If>
        </View>
        <If when={Boolean(props.facts)}>{typeof props.facts === "string" ? <Text class="text-sm text-fg-muted">{props.facts}</Text> : props.facts}</If>
      </View>
      <If when={Boolean(props.actions)}>
        <View class="max-w-full shrink-0 flex-row flex-wrap items-center gap-1.5">{props.actions}</View>
      </If>
    </View>
  );
}
