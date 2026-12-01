import { useRender } from "@base-ui/react/use-render";
import type { ComponentPropsWithRef, MouseEvent, ReactElement, ReactNode } from "react";
import { cx } from "../cx";
import { pressMotion } from "../motion";
import { Tooltip } from "../overlay/Tooltip";
import { Spinner } from "./Spinner";

export type IconButtonVariant = "ghost" | "outline" | "ink" | "danger";
export type IconButtonSize = "sm" | "md" | "lg";

export interface IconButtonProps extends Omit<
  ComponentPropsWithRef<"button">,
  "children" | "aria-label"
> {
  /** The accessible name. Required: an icon-only control without a name does not type-check. */
  label: string;
  icon: ReactNode;
  variant?: IconButtonVariant;
  size?: IconButtonSize;
  /** A toggle: sets `aria-pressed` and the selected colour. */
  pressed?: boolean;
  pending?: boolean;
  /** Show the label as a tooltip. Default true. */
  tooltip?: boolean;
  /** Drawn over a photograph or the black viewer. */
  onMedia?: boolean;
  render?: ReactElement;
}

const base =
  "inline-flex shrink-0 items-center justify-center rounded-md border select-none cursor-pointer " +
  `${pressMotion} ` +
  "active:scale-[0.94] [&_svg]:size-4 [&_svg]:shrink-0 " +
  "disabled:cursor-default disabled:opacity-50 disabled:active:scale-100 aria-busy:cursor-default";

const variantClass: Record<IconButtonVariant, string> = {
  ghost:
    "border-transparent text-fg-muted hover:bg-hover hover:text-fg aria-pressed:text-accent-text",
  outline: "border-border-strong text-fg hover:bg-hover aria-pressed:text-accent-text",
  ink: "border-transparent bg-fg text-ink-fg hover:opacity-90",
  danger: "border-transparent text-danger hover:bg-hover",
};

const onMediaClass =
  "border-transparent text-on-media hover:bg-on-media-hover aria-pressed:bg-on-media-hover";

const sizeClass: Record<IconButtonSize, string> = {
  // A finger gets the density step up (Material's touch density): 36 and 40 px.
  sm: "size-7 pointer-coarse:size-9",
  md: "size-8 pointer-coarse:size-10",
  lg: "size-10",
};

/** An icon-only button. `label` is its accessible name and, by default, its tooltip. */
export function IconButton({
  label,
  icon,
  variant = "ghost",
  size = "md",
  pressed,
  pending = false,
  tooltip = true,
  onMedia = false,
  render,
  className,
  disabled,
  onClick,
  type,
  ref,
  ...rest
}: IconButtonProps) {
  const handleClick = (event: MouseEvent<HTMLButtonElement>) => {
    if (pending || disabled) {
      event.preventDefault();
      event.stopPropagation();
      return;
    }
    onClick?.(event);
  };

  const element = useRender({
    render,
    ref,
    defaultTagName: "button",
    props: {
      ...rest,
      ...(render
        ? { "aria-disabled": disabled || undefined }
        : { type: type ?? "button", disabled }),
      "aria-label": label,
      "aria-pressed": pressed,
      "aria-busy": pending || undefined,
      className: cx(
        base,
        onMedia ? onMediaClass : variantClass[variant],
        sizeClass[size],
        className,
      ),
      onClick: handleClick,
      children: pending ? <Spinner label={null} /> : icon,
    },
  });

  if (!tooltip) return element;
  return <Tooltip content={label}>{element}</Tooltip>;
}
