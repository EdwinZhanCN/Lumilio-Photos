import type { ReactNode } from "react";

export type ControlSize = "sm" | "md" | "lg";

/** Heights: 28 px dense, 32 px default, 40 px first run. */
export const controlHeight: Record<ControlSize, string> = {
  sm: "h-7",
  md: "h-8",
  lg: "h-10",
};

export const controlPadX: Record<ControlSize, string> = {
  sm: "px-2",
  md: "px-2.5",
  lg: "px-3",
};

/** The outlined control surface shared by Input, Select, and Combobox. */
export const controlSurface =
  "flex w-full min-w-0 items-center gap-2 rounded-md border bg-bg text-body text-fg " +
  "transition-[border-color,background-color] duration-fast ease-enter " +
  "has-disabled:opacity-50 has-disabled:cursor-default";

export function controlBorder(invalid: boolean | undefined): string {
  return invalid ? "border-danger" : "border-border-strong";
}

/** The wrapper draws the one global focus ring when its inner input has focus. */
export const wrapperFocusRing =
  "has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2 has-[:focus-visible]:outline-accent";

export const bareInput =
  "min-w-0 flex-1 bg-transparent text-body text-fg outline-none placeholder:text-fg-faint " +
  "disabled:cursor-default";

export const slotIcon = "flex shrink-0 items-center text-fg-subtle [&_svg]:size-4 [&_svg]:shrink-0";

/** A floating list: Select and Combobox popups. */
export const popupSurface =
  "max-h-72 min-w-(--anchor-width) overflow-y-auto rounded-lg border border-border bg-bg-raised p-1 " +
  "text-body text-fg shadow-overlay outline-none origin-(--transform-origin) " +
  "transition-[opacity,transform] duration-base ease-enter " +
  "data-starting-style:scale-95 data-starting-style:opacity-0 " +
  "data-ending-style:scale-95 data-ending-style:opacity-0 data-ending-style:duration-base-exit";

export const optionItem =
  "flex h-8 cursor-default items-center gap-2 rounded-md px-2 text-body select-none outline-none " +
  "data-highlighted:bg-hover data-disabled:text-fg-faint data-disabled:opacity-60";

/** Positioner class for transient popups: above dialogs and the viewer. */
export const popupLayer = "z-tooltip";

export type Label = ReactNode;
