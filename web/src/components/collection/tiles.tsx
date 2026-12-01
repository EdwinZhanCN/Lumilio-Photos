import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { cx } from "@lumilio/ui";

export interface CoverTileProps {
  to: string;
  /** The person's own photograph or artwork: a URL, or a node (a contact sheet). */
  cover?: string | ReactNode;
  title: ReactNode;
  /** The line beneath the title (a place, an artist). */
  caption?: ReactNode;
  /**
   * How many the collection holds, with its unit ("216 assets", "12 tracks"):
   * a number never stands alone. At the right end of the caption line, or the
   * caption line itself when there is no caption.
   */
  countLabel?: string;
  /** An `on-media` control shown over the picture on hover (Play). */
  action?: ReactNode;
  aspect?: "square" | "4/3";
  /** Router state for the link. */
  state?: unknown;
  className?: string;
}

/**
 * A collection with a cover: one photograph at 4 px radius, title and count as
 * text below the picture, never over it. No scrim, no stack, no hover zoom.
 */
export function CoverTile({
  to,
  cover,
  title,
  caption,
  countLabel,
  action,
  aspect = "square",
  state,
  className,
}: CoverTileProps) {
  return (
    <div className={cx("group relative flex min-w-0 flex-col gap-2", className)}>
      <div
        className={cx(
          "relative overflow-hidden rounded-sm bg-bg-sunken transition-transform duration-fast ease-enter group-active:scale-[0.97]",
          aspect === "square" ? "aspect-square" : "aspect-4/3",
        )}
      >
        {typeof cover === "string" ? (
          <img src={cover} alt="" loading="lazy" className="size-full object-cover" />
        ) : (
          cover
        )}
        {action ? (
          <div className="absolute right-2 bottom-2 z-10 opacity-0 transition-opacity duration-fast group-focus-within:opacity-100 group-hover:opacity-100">
            {action}
          </div>
        ) : null}
      </div>
      <div className="flex min-w-0 flex-col">
        <Link
          to={to}
          state={state}
          className="truncate text-body font-medium after:absolute after:inset-0"
        >
          {title}
        </Link>
        {caption !== undefined || countLabel !== undefined ? (
          <div className="flex items-baseline justify-between gap-2 text-caption text-fg-muted">
            {caption !== undefined ? <span className="truncate">{caption}</span> : null}
            {countLabel !== undefined ? (
              <span className="shrink-0 tabular-nums">{countLabel}</span>
            ) : null}
          </div>
        ) : null}
      </div>
    </div>
  );
}

export interface PersonTileProps {
  to: string;
  src?: string | null;
  name: ReactNode;
  count?: number;
  state?: unknown;
  className?: string;
}

/** A person: a circle, with the name and count below. */
export function PersonTile({ to, src, name, count, state, className }: PersonTileProps) {
  return (
    <div className={cx("group relative flex min-w-0 flex-col items-center gap-2", className)}>
      <div className="aspect-square w-full overflow-hidden rounded-full bg-bg-sunken transition-transform duration-fast ease-enter group-active:scale-[0.97]">
        {src ? <img src={src} alt="" loading="lazy" className="size-full object-cover" /> : null}
      </div>
      <div className="flex min-w-0 max-w-full flex-col items-center">
        <Link
          to={to}
          state={state}
          className="max-w-full truncate text-body font-medium after:absolute after:inset-0"
        >
          {name}
        </Link>
        {count !== undefined ? (
          <span className="text-caption text-fg-muted">{count.toLocaleString()}</span>
        ) : null}
      </div>
    </div>
  );
}

export interface TileGridProps {
  children: ReactNode;
  /** Smallest tile width in px. Default 180; people use 120. */
  minTile?: 120 | 180 | 240;
  className?: string;
  "aria-label"?: string;
}

const minTileClass: Record<NonNullable<TileGridProps["minTile"]>, string> = {
  120: "grid-cols-3 sm:grid-cols-[repeat(auto-fill,minmax(120px,1fr))]",
  180: "grid-cols-2 sm:grid-cols-[repeat(auto-fill,minmax(180px,1fr))]",
  240: "grid-cols-2 sm:grid-cols-[repeat(auto-fill,minmax(240px,1fr))]",
};

/** The grid that cover tiles and people sit in. */
export function TileGrid({
  children,
  minTile = 180,
  className,
  "aria-label": ariaLabel,
}: TileGridProps) {
  return (
    <div
      role="list"
      aria-label={ariaLabel}
      className={cx("grid gap-x-4 gap-y-6 [&>*]:min-w-0", minTileClass[minTile], className)}
    >
      {children}
    </div>
  );
}
