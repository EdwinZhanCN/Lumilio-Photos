import { X } from "lucide-react";
import type { ReactNode } from "react";
import { cx, IconButton } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";

export interface SelectionBarProps {
  count: number;
  /** The bulk actions: visible buttons for one to three, a `Menu` beyond that. */
  actions?: ReactNode;
  onClose: () => void;
  className?: string;
}

/** Replaces the header row while assets are selected: close, count, the bulk actions. */
export function SelectionBar({ count, actions, onClose, className }: SelectionBarProps) {
  const { t } = useI18n();
  return (
    <div
      role="toolbar"
      aria-label={t("selection.toolbar", "Selection")}
      className={cx("flex min-h-9 flex-wrap items-center gap-2", className)}
    >
      <IconButton
        label={t("selection.clear", "Clear selection")}
        icon={<X />}
        size="sm"
        onClick={onClose}
      />
      <span className="text-body font-medium" aria-live="polite">
        {t("selection.count", { count, defaultValue: "{{count}} selected" })}
      </span>
      {actions ? (
        <div className="ml-auto flex flex-wrap items-center gap-1.5">{actions}</div>
      ) : null}
    </div>
  );
}
