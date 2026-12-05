import { ChevronDown, ChevronUp } from "lucide-react";
import { createContext, useContext, type ComponentPropsWithRef, type KeyboardEvent } from "react";
import { cx } from "../cx";

export type TableDensity = "comfortable" | "compact";
export type TableAlign = "left" | "right" | "center";
export type TableSort = "asc" | "desc" | null;
/**
 * A column that steps aside when the table's container is narrower than a
 * breakpoint (container queries: `sm` 384 px, `md` 448 px, `lg` 512 px), so
 * a table never scrolls sideways on a phone. Give it to the header cell and
 * to every cell of that column. The first column and the column a person
 * reads a row by never take it.
 */
export type TableHideBelow = "sm" | "md" | "lg";

const hideBelowClass: Record<TableHideBelow, string> = {
  sm: "@max-sm:hidden",
  md: "@max-md:hidden",
  lg: "@max-lg:hidden",
};

const DensityContext = createContext<TableDensity>("comfortable");

const alignClass: Record<TableAlign, string> = {
  left: "text-left",
  right: "text-right",
  center: "text-center",
};

export interface TableProps extends ComponentPropsWithRef<"table"> {
  density?: TableDensity;
  /** Skip the outer rounded border when the table sits inside another container. */
  bare?: boolean;
}

/** Rows of facts about entities. Hairlines between rows, no zebra. */
export function Table({ density = "comfortable", bare = false, className, ...rest }: TableProps) {
  return (
    <DensityContext.Provider value={density}>
      <div
        className={cx(
          "@container max-w-full overflow-x-auto",
          !bare && "rounded-lg border border-border",
        )}
      >
        <table
          data-density={density}
          className={cx("w-full border-collapse text-body text-fg", className)}
          {...rest}
        />
      </div>
    </DensityContext.Provider>
  );
}

export function TableHead(props: ComponentPropsWithRef<"thead">) {
  return <thead {...props} />;
}

export function TableBody(props: ComponentPropsWithRef<"tbody">) {
  return <tbody {...props} />;
}

export interface TableRowProps extends ComponentPropsWithRef<"tr"> {
  selected?: boolean;
}

export function TableRow({ selected, onClick, onKeyDown, className, ...rest }: TableRowProps) {
  const interactive = Boolean(onClick);
  const handleKeyDown = (event: KeyboardEvent<HTMLTableRowElement>) => {
    onKeyDown?.(event);
    if (event.defaultPrevented || !onClick || event.target !== event.currentTarget) return;
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      event.currentTarget.click();
    }
  };
  return (
    <tr
      aria-selected={selected || undefined}
      data-selected={selected || undefined}
      tabIndex={interactive ? 0 : undefined}
      onClick={onClick}
      onKeyDown={interactive ? handleKeyDown : onKeyDown}
      className={cx(
        "border-t border-border in-[thead]:border-t-0",
        interactive && "cursor-pointer transition-colors duration-fast ease-enter hover:bg-hover",
        selected && "bg-accent-soft hover:bg-accent-soft",
        className,
      )}
      {...rest}
    />
  );
}

export interface TableHeaderCellProps extends Omit<ComponentPropsWithRef<"th">, "align"> {
  align?: TableAlign;
  /** Column width in px. */
  width?: number;
  sort?: TableSort;
  /** Makes the header a sort button. */
  onSort?: () => void;
  hideBelow?: TableHideBelow;
}

export function TableHeaderCell({
  align = "left",
  width,
  sort,
  onSort,
  hideBelow,
  className,
  style,
  children,
  ...rest
}: TableHeaderCellProps) {
  const ariaSort =
    sort === "asc" ? "ascending" : sort === "desc" ? "descending" : onSort ? "none" : undefined;
  return (
    <th
      scope="col"
      aria-sort={ariaSort}
      style={width ? { width, ...style } : style}
      className={cx(
        "bg-bg-sunken px-3 py-2 text-label whitespace-nowrap font-medium text-fg-subtle",
        alignClass[align],
        hideBelow && hideBelowClass[hideBelow],
        className,
      )}
      {...rest}
    >
      {onSort ? (
        <button
          type="button"
          onClick={onSort}
          className={cx(
            "inline-flex cursor-pointer items-center gap-1 rounded-sm uppercase hover:text-fg",
            "[&_svg]:size-3 [&_svg]:shrink-0",
            align === "right" && "flex-row-reverse",
            sort && "text-fg",
          )}
        >
          {children}
          {sort === "asc" ? (
            <ChevronUp aria-hidden />
          ) : sort === "desc" ? (
            <ChevronDown aria-hidden />
          ) : (
            <ChevronDown aria-hidden className="opacity-0" />
          )}
        </button>
      ) : (
        children
      )}
    </th>
  );
}

export interface TableCellProps extends Omit<ComponentPropsWithRef<"td">, "align"> {
  align?: TableAlign;
  /** Right-aligned, tabular figures. */
  numeric?: boolean;
  muted?: boolean;
  mono?: boolean;
  /** A zero value: drawn in `fg-faint`. */
  zero?: boolean;
  hideBelow?: TableHideBelow;
  /** The cell's text may wrap: for the column that gives way when the table is narrow. */
  wrap?: boolean;
}

export function TableCell({
  align,
  numeric,
  muted,
  mono,
  zero,
  hideBelow,
  wrap = false,
  className,
  ...rest
}: TableCellProps) {
  const density = useContext(DensityContext);
  const resolved = align ?? (numeric ? "right" : "left");
  return (
    <td
      className={cx(
        "px-3",
        wrap ? "whitespace-normal" : "whitespace-nowrap",
        density === "compact" ? "h-8" : "h-11",
        alignClass[resolved],
        numeric && "tabular-nums",
        mono && "font-mono text-mono",
        zero ? "text-fg-faint" : muted && "text-fg-muted",
        hideBelow && hideBelowClass[hideBelow],
        className,
      )}
      {...rest}
    />
  );
}
