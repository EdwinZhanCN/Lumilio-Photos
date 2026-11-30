import type { ReactNode } from "react";
import { cx } from "@lumilio/ui";

export type WorkbenchSurround = "black" | "canvas" | "page";

export interface WorkbenchPageProps {
  /** The object the page is built around; it fills the page. */
  children: ReactNode;
  /** The one thin bar. Closing all panels leaves only the object and this. */
  bar?: ReactNode;
  /** A tool rail docked to the left edge. */
  leftRail?: ReactNode;
  /** A `SidePanel` docked to the right edge; it pushes the object, never floats over it. */
  panel?: ReactNode;
  /** A strip docked to the bottom edge (a filmstrip, a status sentence). */
  footer?: ReactNode;
  /**
   * Achromatic so colour judgement is not biased. `black` is the viewer, dark
   * in both themes; `canvas` is a neutral grey that follows the theme (Studio,
   * the map of meaning); `page` is where no photograph is judged.
   */
  surround?: WorkbenchSurround;
  className?: string;
}

const surroundClass: Record<WorkbenchSurround, string> = {
  black: "bg-media-black text-on-media",
  canvas: "bg-canvas text-fg",
  page: "bg-bg text-fg",
};

/** Workbench grammar: a page built around one object, with panels docked to its edges. */
export function WorkbenchPage({
  children,
  bar,
  leftRail,
  panel,
  footer,
  surround = "page",
  className,
}: WorkbenchPageProps) {
  return (
    <div
      data-grammar="workbench"
      data-surround={surround}
      className={cx("flex h-full min-h-0 flex-col", surroundClass[surround], className)}
    >
      {bar ? <div className="shrink-0">{bar}</div> : null}
      <div className="flex min-h-0 flex-1">
        {leftRail ? <div className="shrink-0">{leftRail}</div> : null}
        <div className="relative min-h-0 min-w-0 flex-1">{children}</div>
        {panel}
      </div>
      {footer ? <div className="shrink-0">{footer}</div> : null}
    </div>
  );
}
