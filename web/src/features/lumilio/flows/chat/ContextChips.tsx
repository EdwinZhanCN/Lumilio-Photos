import type { ReactNode } from "react";
import { useI18n } from "@/lib/i18n.tsx";
import { useContextStore, type ContextContribution } from "@/lib/assistant";
import { ScopeChip } from "./ScopeChip";

type ContextChipsProps = {
  contributions: ContextContribution[];
  /** Rendered before the context chips, in the same row (e.g. the mode chip).
   * When present the row shows even if there are no context contributions. */
  leading?: ReactNode;
};

/** What the next turn will carry: the current selection or the asset being viewed. */
export function ContextChips({ contributions, leading }: ContextChipsProps) {
  const { t } = useI18n();
  const exclude = useContextStore((s) => s.exclude);

  if (!leading && contributions.length === 0) return null;

  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {leading}
      {contributions.map((item) => (
        <ScopeChip
          key={item.id}
          removeLabel={t("lumilio.context.remove", "Remove")}
          onRemove={() => exclude(item.id)}
        >
          {item.label}
        </ScopeChip>
      ))}
    </div>
  );
}
