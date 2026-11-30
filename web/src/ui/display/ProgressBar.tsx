import type { ComponentPropsWithRef } from "react";
import { cx } from "../cx";

export interface ProgressBarProps extends Omit<ComponentPropsWithRef<"div">, "role"> {
  value?: number;
  max?: number;
  /** `neutral` is a quantity; `accent` is work in progress. */
  tone?: "neutral" | "accent";
  /** Work of unknown length: an accent bar at a fixed partial width, not animated. */
  indeterminate?: boolean;
  "aria-label": string;
}

/** A 4 px bar. */
export function ProgressBar({
  value = 0,
  max = 100,
  tone = "neutral",
  indeterminate = false,
  className,
  ...rest
}: ProgressBarProps) {
  const safeMax = max > 0 ? max : 100;
  const clamped = Math.min(Math.max(Number.isFinite(value) ? value : 0, 0), safeMax);
  const percent = indeterminate ? 40 : (clamped / safeMax) * 100;
  return (
    <div
      role="progressbar"
      aria-valuemin={0}
      aria-valuemax={safeMax}
      aria-valuenow={indeterminate ? undefined : clamped}
      data-tone={indeterminate ? "accent" : tone}
      className={cx("h-1 overflow-hidden rounded-full bg-border", className)}
      {...rest}
    >
      <div
        className={cx(
          "h-full rounded-full transition-[width] duration-slow ease-enter",
          indeterminate || tone === "accent" ? "bg-accent" : "bg-fg-subtle",
        )}
        style={{ width: `${percent}%` }}
      />
    </div>
  );
}
