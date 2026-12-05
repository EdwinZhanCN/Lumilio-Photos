import type { ReactNode } from "react";
import { cx } from "@lumilio/ui";

export interface PageHeaderProps {
  /** The page title, in `page` type. No icon: the navigation already shows it. */
  title: ReactNode;
  /** A count that belongs to the title: the number after it, muted. */
  count?: number;
  /** Optional one line of facts under the title. */
  facts?: ReactNode;
  /** An archive label above the title ("Music Album"). */
  eyebrow?: ReactNode;
  /** A picture beside the title; only a person's circle and a Music Album's artwork use it. */
  leading?: ReactNode;
  /** Controls on the right; the primary is rightmost. */
  actions?: ReactNode;
  className?: string;
}

/** The one header row of a page: title, count, optional facts, actions. */
export function PageHeader({
  title,
  count,
  facts,
  eyebrow,
  leading,
  actions,
  className,
}: PageHeaderProps) {
  return (
    <header className={cx("flex min-w-0 flex-wrap items-end gap-x-3 gap-y-2", className)}>
      {leading ? <div className="shrink-0">{leading}</div> : null}
      <div className="flex min-w-40 flex-1 flex-col">
        {eyebrow ? <span className="text-label text-fg-subtle">{eyebrow}</span> : null}
        <div className="flex min-w-0 items-baseline gap-2">
          <h1 className="min-w-0 truncate text-page">{title}</h1>
          {count !== undefined ? (
            <span className="shrink-0 text-body text-fg-muted tabular-nums">
              {count.toLocaleString()}
            </span>
          ) : null}
        </div>
        {facts ? <p className="text-body text-fg-muted">{facts}</p> : null}
      </div>
      {actions ? (
        <div className="flex shrink-0 flex-wrap items-center gap-1.5">{actions}</div>
      ) : null}
    </header>
  );
}
