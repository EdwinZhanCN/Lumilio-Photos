import type { ComponentPropsWithRef } from "react";
import { cx } from "../cx";

/** Joins adjacent buttons into one control: shared edges, outer corners only. */
export function ButtonGroup({ className, ...rest }: ComponentPropsWithRef<"div">) {
  return (
    <div
      role="group"
      className={cx(
        "inline-flex items-center [&>*]:rounded-none [&>*:first-child]:rounded-l-md [&>*:last-child]:rounded-r-md [&>*:not(:first-child)]:-ml-px",
        className,
      )}
      {...rest}
    />
  );
}
