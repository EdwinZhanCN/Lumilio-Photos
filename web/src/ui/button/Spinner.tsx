import { cx } from "../cx";
import { useUiStrings } from "../strings";

export interface SpinnerProps {
  /** Edge length in px. */
  size?: 12 | 16 | 20 | 24;
  /** Accessible name; defaults to the provider's "Loading". Pass `null` when a parent already announces the wait. */
  label?: string | null;
  className?: string;
}

/**
 * A control that is waiting. The one thing in the interface allowed to repeat
 * (DESIGN.md, Feedback).
 */
export function Spinner({ size = 16, label, className }: SpinnerProps) {
  const strings = useUiStrings();
  const name = label === undefined ? strings.loading : label;
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 16 16"
      fill="none"
      role={name ? "status" : undefined}
      aria-label={name ?? undefined}
      aria-hidden={name ? undefined : true}
      className={cx("shrink-0 animate-spin", className)}
    >
      <circle cx="8" cy="8" r="6.25" stroke="currentColor" strokeOpacity="0.25" strokeWidth="1.5" />
      <path
        d="M14.25 8A6.25 6.25 0 0 0 8 1.75"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinecap="round"
      />
    </svg>
  );
}
