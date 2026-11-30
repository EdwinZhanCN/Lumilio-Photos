import { useEffect, useRef, type ComponentPropsWithRef } from "react";
import { cx } from "../cx";

export interface CountProps extends Omit<ComponentPropsWithRef<"span">, "children"> {
  value: number;
  format?: (value: number) => string;
  /** Draw a zero in `fg-faint`. */
  zeroMuted?: boolean;
}

const defaultFormat = (value: number) => value.toLocaleString();

/** A number that slides to its new value when it changes while mounted. */
export function Count({
  value,
  format = defaultFormat,
  zeroMuted = false,
  className,
  ref,
  ...rest
}: CountProps) {
  const inner = useRef<HTMLSpanElement>(null);
  const previous = useRef(value);

  useEffect(() => {
    const before = previous.current;
    previous.current = value;
    const node = inner.current;
    if (before === value || !node || typeof node.animate !== "function") return;
    if (window.matchMedia?.("(prefers-reduced-motion: reduce)").matches) return;
    const offset = value > before ? 6 : -6;
    const animation = node.animate(
      [
        { transform: `translateY(${offset}px)`, opacity: 0 },
        { transform: "translateY(0)", opacity: 1 },
      ],
      { duration: 120, easing: "cubic-bezier(0.2, 0, 0, 1)" },
    );
    return () => animation.cancel();
  }, [value]);

  return (
    <span
      ref={ref}
      aria-live="off"
      className={cx(
        "inline-block overflow-hidden align-bottom tabular-nums",
        zeroMuted && value === 0 && "text-fg-faint",
        className,
      )}
      {...rest}
    >
      <span ref={inner} className="inline-block">
        {format(value)}
      </span>
    </span>
  );
}
