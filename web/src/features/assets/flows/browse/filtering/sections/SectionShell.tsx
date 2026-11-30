import { Lock } from "lucide-react";
import { memo, type ReactNode } from "react";
import { Button } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";

interface SectionShellProps {
  title: string;
  /**
   * A section is active purely because it holds a value; there is no enable
   * switch. Sections whose control clears itself (a select's "All" option)
   * omit `onClear` and get no header button.
   */
  active?: boolean;
  onClear?: () => void;
  locked?: boolean;
  children: ReactNode;
}

/** A labelled group of controls in the filter panel. */
export const SectionShell = memo(function SectionShell({
  title,
  active,
  onClear,
  locked,
  children,
}: SectionShellProps) {
  const { t } = useI18n();

  return (
    <div role="group" aria-label={title} className="flex min-w-0 flex-col gap-1.5">
      <div className="flex min-h-7 items-center justify-between">
        <span className="flex items-center gap-1 text-body font-medium">
          {title}
          {locked ? (
            <span className="inline-flex items-center gap-1 text-caption font-normal text-fg-subtle">
              <Lock className="size-3" aria-hidden="true" />
              {t("assets.filterTool.sectionShell.locked", "Locked by this view")}
            </span>
          ) : null}
        </span>
        {onClear && active && !locked ? (
          <Button variant="ghost" size="sm" onClick={onClear}>
            {t("assets.filterTool.sectionShell.clear", "Clear")}
          </Button>
        ) : null}
      </div>
      {children}
    </div>
  );
});
