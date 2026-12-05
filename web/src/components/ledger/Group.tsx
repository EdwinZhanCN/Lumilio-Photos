import { MoreHorizontal } from "lucide-react";
import { createContext, useContext, type CSSProperties, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { cx, Icon, IconButton, Menu, type IconName } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";

export interface GroupColumn {
  /** The column head, in `label` type. */
  label: string;
  /** Numerals are right-aligned. Default `left`. */
  align?: "left" | "right";
  /** Fixed width in px; without it the column fits its content. */
  width?: number;
}

interface GroupContextValue {
  columns: GroupColumn[];
}

const GroupContext = createContext<GroupContextValue>({ columns: [] });

export interface GroupProps {
  /**
   * The facts every row has, one column each. Cells sit at the same position in
   * every row, and the group gains a header row as soon as it has two.
   */
  columns?: GroupColumn[];
  /** Head of the name column; shown with the header row. */
  nameLabel?: string;
  /** Content above the rows inside the outline (a Storage Location's path and capacity). */
  lead?: ReactNode;
  children: ReactNode;
  className?: string;
  "aria-label"?: string;
}

/**
 * A Ledger group: a hairline-bordered list of rows, 10 px radius, no shadow,
 * no zebra striping. Rows share one grid, so cells align without a table.
 */
export function Group({
  columns = [],
  nameLabel,
  lead,
  children,
  className,
  "aria-label": ariaLabel,
}: GroupProps) {
  const tabular = columns.length > 0;
  const template = [
    "minmax(0, 1fr)",
    ...columns.map((column) => (column.width ? `${column.width}px` : "auto")),
    "auto",
    "auto",
  ].join(" ");
  const style = { "--group-columns": template } as CSSProperties;

  return (
    <GroupContext.Provider value={{ columns }}>
      <div
        className={cx("overflow-hidden rounded-lg border border-border bg-bg", className)}
        style={style}
      >
        {lead ? (
          <div className="border-b border-border bg-bg-sunken px-3.5 py-3">{lead}</div>
        ) : null}
        <div
          role={tabular ? "table" : "list"}
          aria-label={ariaLabel}
          className="sm:grid sm:grid-cols-(--group-columns) sm:gap-x-4"
        >
          {columns.length >= 2 ? (
            <div
              role="row"
              className="hidden bg-bg-sunken px-3.5 py-2 text-label text-fg-subtle sm:col-span-full sm:grid sm:grid-cols-subgrid"
            >
              <span role="columnheader">{nameLabel}</span>
              {columns.map((column) => (
                <span
                  key={column.label}
                  role="columnheader"
                  className={column.align === "right" ? "text-right" : undefined}
                >
                  {column.label}
                </span>
              ))}
              <span role="columnheader" />
              <span role="columnheader" />
            </div>
          ) : null}
          {children}
        </div>
      </div>
    </GroupContext.Provider>
  );
}

export interface RowProps {
  /** The thing's name, in `body-strong`. */
  name: ReactNode;
  /** One static sentence that says what the thing is. */
  description?: ReactNode;
  /** A technical string (path, host) under the name, in monospace. */
  mono?: ReactNode;
  /** A tier-one icon, when the row is one of the product's nouns. */
  icon?: IconName;
  /** Anything else in the leading slot (a status icon, an avatar, a thumbnail). */
  leading?: ReactNode;
  /** One cell per `Group` column, in order. `null` draws a dash. */
  cells?: ReactNode[];
  /** A `Badge`, only when the state is not normal. */
  state?: ReactNode;
  /** At most one visible action. */
  action?: ReactNode;
  /** `MenuItem`s for rare actions; destructive last, after a separator. */
  menu?: ReactNode;
  /** Accessible name of the overflow menu; defaults to "More actions". */
  menuLabel?: string;
  /** Makes the name a link that covers the row. */
  to?: string;
  className?: string;
  /**
   * Identity hooks for tests (`data-testid`, `data-<id>`): a row's name is not
   * unique, so a spec scopes a row by the id it carries.
   */
  [data: `data-${string}`]: string | undefined;
}

/** A Ledger row: 44 px (56 px with a description). Name, facts in cells, a state, one action. */
export function Row({
  name,
  description,
  mono,
  icon,
  leading,
  cells = [],
  state,
  action,
  menu,
  menuLabel,
  to,
  className,
  ...data
}: RowProps) {
  const { t } = useI18n();
  const { columns } = useContext(GroupContext);
  const tabular = columns.length > 0;
  const cellRole = tabular ? "cell" : undefined;

  return (
    <div
      {...data}
      role={tabular ? "row" : "listitem"}
      className={cx(
        "relative flex min-h-11 flex-wrap items-center gap-x-4 gap-y-1 border-t border-border px-3.5 py-1.5 first:border-t-0",
        "sm:col-span-full sm:grid sm:grid-cols-subgrid sm:flex-nowrap",
        to && "transition-colors duration-fast hover:bg-hover",
        className,
      )}
    >
      <div role={cellRole} className="flex min-w-40 flex-1 items-center gap-3 sm:min-w-0">
        {icon ? <Icon name={icon} className="shrink-0 text-fg-muted" /> : leading}
        <div className="flex min-w-0 flex-col">
          {to ? (
            <Link to={to} className="truncate text-body font-medium after:absolute after:inset-0">
              {name}
            </Link>
          ) : (
            <span className="truncate text-body font-medium">{name}</span>
          )}
          {mono ? <span className="truncate font-mono text-mono text-fg-muted">{mono}</span> : null}
          {description ? <span className="text-caption text-fg-muted">{description}</span> : null}
        </div>
      </div>
      {columns.map((column, index) => {
        const cell = cells[index];
        return (
          <div
            key={column.label}
            role={cellRole}
            className={cx(
              "flex items-baseline gap-2 text-body text-fg-muted tabular-nums max-sm:basis-full",
              column.align === "right" && "sm:justify-end sm:text-right",
            )}
          >
            <span className="w-24 shrink-0 text-caption text-fg-subtle sm:hidden">
              {column.label}
            </span>
            {cell === null || cell === undefined ? <span className="text-fg-faint">—</span> : cell}
          </div>
        );
      })}
      {/* Both trailing cells are always present so every row keeps the group's grid. */}
      <div role={cellRole} className={cx("flex items-center", !state && "max-sm:hidden")}>
        {state}
      </div>
      {
        <div
          role={cellRole}
          className={cx(
            "relative flex items-center justify-end gap-1.5 max-sm:basis-full",
            !action && !menu && "max-sm:hidden",
          )}
        >
          {action}
          {menu ? (
            <Menu
              align="end"
              trigger={
                <IconButton
                  label={menuLabel ?? t("common.moreActions", "More actions")}
                  icon={<MoreHorizontal />}
                  size="sm"
                />
              }
            >
              {menu}
            </Menu>
          ) : null}
        </div>
      }
    </div>
  );
}
