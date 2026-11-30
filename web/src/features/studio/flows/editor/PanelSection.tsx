import React from "react";
import { Disclosure } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";

type PanelSectionProps = {
  title: string;
  /** The section holds a change from its default. */
  modified?: boolean;
  defaultOpen?: boolean;
  children: React.ReactNode;
};

/** One foldable section of a Studio panel, hairline-separated from the next. */
export function PanelSection({
  title,
  modified = false,
  defaultOpen = false,
  children,
}: PanelSectionProps): React.JSX.Element {
  const { t } = useI18n();
  return (
    <Disclosure
      defaultOpen={defaultOpen}
      className="border-b border-border pb-3 last:border-b-0"
      title={
        <>
          {title}
          {modified ? (
            <span className="text-caption font-normal text-fg-subtle">
              {t("studio.panel.modified", { defaultValue: "Changed" })}
            </span>
          ) : null}
        </>
      }
    >
      {children}
    </Disclosure>
  );
}
