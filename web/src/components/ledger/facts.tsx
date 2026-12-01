import type { CSSProperties, ReactNode } from "react";
import { cx, ProgressBar } from "@lumilio/ui";

export interface SpecStripItem {
  label: string;
  /** `null` or `undefined` draws a dash, so every measurement keeps its slot. */
  value: ReactNode | null | undefined;
}

export interface SpecStripProps {
  items: SpecStripItem[];
  /** Drawn in a `black` or `surround` Workbench panel. */
  onMedia?: boolean;
  className?: string;
}

/**
 * Several measurements of one object: equal fixed slots on one line, so the
 * eye learns where each measurement lives.
 */
export function SpecStrip({ items, onMedia = false, className }: SpecStripProps) {
  const style: CSSProperties = {
    gridTemplateColumns: `repeat(${items.length}, minmax(0, 120px))`,
  };
  return (
    <dl className={cx("grid gap-x-4", className)} style={style}>
      {items.map((item) => (
        <div key={item.label} className="flex min-w-0 flex-col gap-0.5">
          <dt
            className={cx(
              "truncate text-label",
              onMedia ? "text-on-media-muted" : "text-fg-subtle",
            )}
          >
            {item.label}
          </dt>
          <dd className="truncate text-body font-medium tabular-nums">
            {item.value === null || item.value === undefined ? (
              <span className={onMedia ? "text-on-media-muted" : "text-fg-faint"}>—</span>
            ) : (
              item.value
            )}
          </dd>
        </div>
      ))}
    </dl>
  );
}

export interface DefinitionListItem {
  label: string;
  value: ReactNode | null | undefined;
}

export interface DefinitionListProps {
  items: DefinitionListItem[];
  /** Width of the label column in px. Default 96. */
  labelWidth?: number;
  onMedia?: boolean;
  className?: string;
}

/** Properties and their values: a label column in `fg-subtle`, a value column. */
export function DefinitionList({
  items,
  labelWidth = 96,
  onMedia = false,
  className,
}: DefinitionListProps) {
  const style: CSSProperties = { gridTemplateColumns: `${labelWidth}px minmax(0, 1fr)` };
  return (
    <dl className={cx("grid gap-x-3 gap-y-1.5 text-body", className)} style={style}>
      {items.map((item) => (
        <div key={item.label} className="contents">
          <dt className={onMedia ? "text-on-media-muted" : "text-fg-subtle"}>{item.label}</dt>
          <dd className="min-w-0 break-words">
            {item.value === null || item.value === undefined ? (
              <span className={onMedia ? "text-on-media-muted" : "text-fg-faint"}>—</span>
            ) : (
              item.value
            )}
          </dd>
        </div>
      ))}
    </dl>
  );
}

export interface CapacityBarProps {
  used: number;
  total: number;
  "aria-label": string;
  className?: string;
}

/** A quantity drawn as a straight bar, in one neutral colour. Its numbers sit beside it in a `SpecStrip`. */
export function CapacityBar({ used, total, "aria-label": ariaLabel, className }: CapacityBarProps) {
  return (
    <ProgressBar
      value={total > 0 ? Math.min(used, total) : 0}
      max={total > 0 ? total : 1}
      tone="neutral"
      aria-label={ariaLabel}
      className={className}
    />
  );
}

export interface StatusSentenceProps {
  /** `ok` nothing needs the person; `busy` work is in progress; `attention` something needs them. */
  tone: "ok" | "busy" | "attention";
  /** A real sentence, with a verb and a full stop. Wrap the part that matters in `<b>`. */
  children: ReactNode;
  /** When the facts were last checked. */
  caption?: ReactNode;
  className?: string;
}

const dotClass: Record<StatusSentenceProps["tone"], string> = {
  ok: "bg-fg-faint",
  busy: "bg-accent",
  attention: "bg-warning",
};

/** The first thing on a status page: one sentence that answers "does anything need me?". */
export function StatusSentence({ tone, children, caption, className }: StatusSentenceProps) {
  return (
    <div role="status" data-tone={tone} className={cx("flex flex-col gap-0.5", className)}>
      <p className="flex items-baseline gap-2 text-body text-fg-muted [&_b]:font-medium [&_b]:text-fg">
        <span
          aria-hidden
          className={cx("size-2 shrink-0 translate-y-[-1px] rounded-full", dotClass[tone])}
        />
        <span>{children}</span>
      </p>
      {caption ? <p className="pl-4 text-caption text-fg-subtle">{caption}</p> : null}
    </div>
  );
}
