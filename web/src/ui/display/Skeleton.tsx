import type { ComponentPropsWithRef } from "react";
import { cx } from "../cx";

/** A static placeholder block, sized by `className`. It does not shimmer. */
export function Skeleton({ className, ...rest }: ComponentPropsWithRef<"div">) {
  return <div aria-hidden className={cx("rounded-sm bg-bg-sunken", className)} {...rest} />;
}
