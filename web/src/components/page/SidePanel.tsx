import { X } from "lucide-react";
import type { ReactNode } from "react";
import { cx, IconButton } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";

export interface SidePanelProps {
  title?: ReactNode;
  onClose?: () => void;
  /** 360 px for properties, 240 px for a facts column. */
  width?: 240 | 320 | 360 | 400;
  /** Drawn for a `black` or `surround` Workbench. */
  onMedia?: boolean;
  /** Controls beside the title. */
  actions?: ReactNode;
  children: ReactNode;
  className?: string;
  "aria-label"?: string;
}

const widthClass: Record<NonNullable<SidePanelProps["width"]>, string> = {
  240: "w-full sm:w-60",
  320: "w-full sm:w-80",
  360: "w-full sm:w-[360px]",
  400: "w-full sm:w-[400px]",
};

/** A panel docked to the right edge of a Workbench: a spec strip and definition lists live here. */
export function SidePanel({
  title,
  onClose,
  width = 360,
  onMedia = false,
  actions,
  children,
  className,
  "aria-label": ariaLabel,
}: SidePanelProps) {
  const { t } = useI18n();
  return (
    <aside
      aria-label={ariaLabel ?? (typeof title === "string" ? title : undefined)}
      className={cx(
        "flex min-h-0 shrink-0 flex-col border-l",
        widthClass[width],
        onMedia
          ? "border-on-media-border bg-media-panel text-on-media"
          : "border-border bg-bg text-fg",
        className,
      )}
    >
      {title || onClose || actions ? (
        <div className="flex h-12 shrink-0 items-center gap-2 px-4">
          <h2 className="min-w-0 flex-1 truncate text-title">{title}</h2>
          {actions}
          {onClose ? (
            <IconButton
              label={t("common.close", "Close")}
              icon={<X />}
              size="sm"
              onMedia={onMedia}
              onClick={onClose}
            />
          ) : null}
        </div>
      ) : null}
      <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 pb-4">{children}</div>
    </aside>
  );
}
