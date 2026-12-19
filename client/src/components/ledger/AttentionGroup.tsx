// The attention group that exists only while something needs the person
// (mirrors web/src/components/ledger/AttentionGroup.tsx).
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import { Section } from "../page/Section";
import { Group } from "./Group";

export interface AttentionGroupProps {
  /** Whether anything needs attention; renders nothing when false. */
  show: boolean;
  /** `Row`s, one per thing that needs the person. */
  children?: JSX.Element;
  label?: string;
  description?: string;
}

export function AttentionGroup(props: AttentionGroupProps) {
  return (
    <If when={props.show}>
      <Section
        label={props.label ?? t("ledger.attention.label")}
        description={props.description ?? t("ledger.attention.description")}
      >
        <Group>{props.children}</Group>
      </Section>
    </If>
  );
}
