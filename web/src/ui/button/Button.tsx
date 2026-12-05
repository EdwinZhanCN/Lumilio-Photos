import { useRender } from "@base-ui/react/use-render";
import type { ComponentPropsWithRef, MouseEvent, ReactElement, ReactNode } from "react";
import { cx } from "../cx";
import { pressMotion } from "../motion";
import { Spinner } from "./Spinner";

export type ButtonVariant = "ink" | "outline" | "ghost" | "danger" | "link";
export type ButtonSize = "sm" | "md" | "lg";

export interface ButtonProps extends Omit<ComponentPropsWithRef<"button">, "children"> {
  /** `ink` is the one primary of a surface. Default `outline`. */
  variant?: ButtonVariant;
  /** `sm` 28 px, `md` 32 px, `lg` 40 px (first run only). */
  size?: ButtonSize;
  /** Waiting on its own action: keeps the width, ignores a second activation. */
  pending?: boolean;
  leadingIcon?: ReactNode;
  trailingIcon?: ReactNode;
  fullWidth?: boolean;
  /** Replace the rendered element, e.g. `render={<Link to="/x" />}`. */
  render?: ReactElement;
  children?: ReactNode;
}

const base =
  "inline-flex shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border " +
  "text-body font-medium select-none cursor-pointer " +
  `${pressMotion} ` +
  "active:scale-[0.97] [&_svg]:size-4 [&_svg]:shrink-0 " +
  "disabled:cursor-default disabled:opacity-50 disabled:active:scale-100 " +
  "aria-disabled:cursor-default aria-disabled:active:scale-100 aria-busy:cursor-default";

export const buttonVariantClass: Record<ButtonVariant, string> = {
  ink: "border-transparent bg-fg text-ink-fg hover:opacity-90",
  outline: "border-border-strong bg-transparent text-fg hover:bg-hover",
  ghost: "border-transparent bg-transparent text-fg-muted hover:bg-hover hover:text-fg",
  danger: "border-transparent bg-danger text-ink-fg hover:opacity-90",
  link: "border-transparent bg-transparent text-accent-text underline-offset-2 hover:underline",
};

// A finger gets the density step up (Material's touch density): 36 and 40 px.
const sizeClass: Record<ButtonSize, string> = {
  sm: "h-7 px-2.5 pointer-coarse:h-9",
  md: "h-8 px-3 pointer-coarse:h-10",
  lg: "h-10 px-4",
};

const linkSizeClass: Record<ButtonSize, string> = {
  sm: "h-7 px-0 pointer-coarse:h-9",
  md: "h-8 px-0 pointer-coarse:h-10",
  lg: "h-10 px-0",
};

/**
 * The button. Variants are a closed vocabulary; there is one `ink` button per
 * surface and no orange button (DESIGN.md rule 3).
 */
export function Button({
  variant = "outline",
  size = "md",
  pending = false,
  leadingIcon,
  trailingIcon,
  fullWidth = false,
  render,
  className,
  children,
  disabled,
  onClick,
  type,
  ref,
  ...rest
}: ButtonProps) {
  const handleClick = (event: MouseEvent<HTMLButtonElement>) => {
    if (pending || disabled) {
      event.preventDefault();
      event.stopPropagation();
      return;
    }
    onClick?.(event);
  };

  return useRender({
    render,
    ref,
    defaultTagName: "button",
    props: {
      ...rest,
      // A rendered link has no `type`/`disabled`; only the native button gets them.
      ...(render
        ? { "aria-disabled": disabled || undefined }
        : { type: type ?? "button", disabled }),
      "aria-busy": pending || undefined,
      "data-variant": variant,
      className: cx(
        base,
        buttonVariantClass[variant],
        variant === "link" ? linkSizeClass[size] : sizeClass[size],
        fullWidth && "w-full",
        className,
      ),
      onClick: handleClick,
      children: (
        <>
          {pending ? <Spinner label={null} /> : leadingIcon}
          {children}
          {trailingIcon}
        </>
      ),
    },
  });
}
