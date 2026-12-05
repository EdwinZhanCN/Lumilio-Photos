import type { ReactNode } from "react";
import { cx } from "@lumilio/ui";

export interface TablePageProps {
  /** The one header row: a `PageHeader`. */
  header: ReactNode;
  /** A `SelectionBar`; while set it replaces the header row. */
  selection?: ReactNode;
  /** A row of removable filter chips under the header. Nothing else sits above the first photograph. */
  toolbar?: ReactNode;
  /** The media grid (or cover tiles). */
  children: ReactNode;
  /**
   * `page` (default) scrolls the body here. `content` leaves scrolling to the
   * child, for a virtualised grid that owns its scroll container.
   */
  scroll?: "page" | "content";
  className?: string;
}

/** Table grammar: a page made of media. One header row, then the grid edge to edge. */
export function TablePage({
  header,
  selection,
  toolbar,
  children,
  scroll = "page",
  className,
}: TablePageProps) {
  return (
    <div data-grammar="table" className={cx("flex h-full min-h-0 flex-col bg-bg", className)}>
      <div className="shrink-0 px-4 pt-5 pb-3 sm:px-6">{selection ?? header}</div>
      {toolbar ? <div className="shrink-0 px-4 pb-3 sm:px-6">{toolbar}</div> : null}
      <div
        className={cx(
          "min-h-0 flex-1",
          scroll === "page" ? "overflow-y-auto px-4 pb-6 sm:px-6" : "flex flex-col overflow-hidden",
        )}
      >
        {children}
      </div>
    </div>
  );
}
