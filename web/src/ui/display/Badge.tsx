import type { ComponentPropsWithRef, ReactNode } from "react";
import { cx } from "../cx";

export type BadgeTone = "neutral" | "warning" | "danger" | "success" | "accent";
export type BadgeVariant = "outline" | "plain";

export interface BadgeProps extends ComponentPropsWithRef<"span"> {
  /** Neutral by default; colour is for a warning or a failure. */
  tone?: BadgeTone;
  /** `outline` draws a border (a kind or format); `plain` is a state word with an icon. */
  variant?: BadgeVariant;
  icon?: ReactNode;
}

const toneClass: Record<BadgeTone, string> = {
  neutral: "text-fg-muted border-border-strong",
  warning: "text-warning border-current/30",
  danger: "text-danger border-current/30",
  success: "text-success border-current/30",
  accent: "text-accent-text border-current/30",
};

/** A kind, format, or state: outlined, never filled. */
export function Badge({
  tone = "neutral",
  variant = "outline",
  icon,
  className,
  children,
  ...rest
}: BadgeProps) {
  return (
    <span
      data-tone={tone}
      data-variant={variant}
      className={cx(
        "inline-flex items-center gap-1 text-caption font-medium whitespace-nowrap [&_svg]:size-3 [&_svg]:shrink-0",
        variant === "outline" ? "h-5 px-1.5 rounded-sm border" : "h-5",
        toneClass[tone],
        variant === "plain" && "border-0",
        className,
      )}
      {...rest}
    >
      {icon}
      {children}
    </span>
  );
}
