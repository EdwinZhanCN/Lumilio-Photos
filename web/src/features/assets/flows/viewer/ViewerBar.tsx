import { X } from "lucide-react";
import type { ReactNode } from "react";
import { IconButton } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";

export interface ViewerPosition {
  /** Zero-based index of the open asset. */
  index: number;
  total: number;
}

interface ViewerBarProps {
  /** The date the asset was made, as its name. */
  title: string;
  /** Shown beneath the title only when the position in the collection is known. */
  position?: ViewerPosition;
  onClose: () => void;
  /** The tools on the right. */
  children: ReactNode;
}

/** The viewer's one 48 px bar: close and the date on the left, the tools on the right. */
export function ViewerBar({ title, position, onClose, children }: ViewerBarProps) {
  const { t, i18n } = useI18n();
  const format = new Intl.NumberFormat(i18n.resolvedLanguage || i18n.language);
  return (
    <header className="flex h-12 items-center gap-1 px-3 text-on-media">
      <IconButton onMedia label={t("common.close")} icon={<X />} onClick={onClose} />
      <div className="ml-1 flex min-w-0 flex-col">
        <p className="truncate text-body font-medium">{title}</p>
        {position ? (
          <p className="text-caption text-on-media-muted">
            {t("assets.viewer.position", "{{index}} of {{total}}", {
              index: format.format(position.index + 1),
              total: format.format(position.total),
            })}
          </p>
        ) : null}
      </div>
      <div className="ml-auto flex shrink-0 items-center gap-1">{children}</div>
    </header>
  );
}
