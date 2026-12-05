import type { ComponentPropsWithRef } from "react";
import { cx } from "../cx";

/** A keyboard shortcut. */
export function Kbd({ className, ...rest }: ComponentPropsWithRef<"kbd">) {
  return (
    <kbd
      className={cx(
        "inline-flex items-center rounded-sm border border-border px-1 font-mono text-caption text-fg-subtle",
        className,
      )}
      {...rest}
    />
  );
}
