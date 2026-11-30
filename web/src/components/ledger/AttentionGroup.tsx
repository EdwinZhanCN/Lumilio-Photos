import { Children, type ReactNode } from "react";
import { useI18n } from "@/lib/i18n.tsx";
import { Section } from "../page/Section";
import { Group } from "./Group";

export interface AttentionGroupProps {
  /** `Row`s, one per thing that needs the person. Renders nothing when empty. */
  children: ReactNode;
  label?: string;
  description?: string;
}

/** The group that exists only while something needs the person. */
export function AttentionGroup({ children, label, description }: AttentionGroupProps) {
  const { t } = useI18n();
  if (Children.toArray(children).length === 0) return null;
  return (
    <Section
      label={label ?? t("ledger.attention.label", "Needs attention")}
      description={
        description ?? t("ledger.attention.description", "Shown only while something needs you.")
      }
    >
      <Group>{children}</Group>
    </Section>
  );
}
