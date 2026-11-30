import { Popover as BasePopover } from "@base-ui/react/popover";
import type { ReactElement, ReactNode } from "react";
import { floatingLayerClass, useOverlayLevel, useThemeScopeProps } from "./layer";

export interface PopoverProps {
  trigger: ReactElement;
  title?: ReactNode;
  align?: "start" | "center" | "end";
  side?: "top" | "bottom" | "left" | "right";
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  /** Label for the popup when there is no `title`. */
  "aria-label"?: string;
  children: ReactNode;
}

const popupClass =
  "max-h-(--available-height) max-w-[min(24rem,var(--available-width))] overflow-y-auto rounded-lg border border-border " +
  "bg-bg-raised p-3 text-fg shadow-overlay outline-none origin-(--transform-origin) " +
  "transition-[opacity,transform] duration-base ease-enter " +
  "data-starting-style:scale-95 data-starting-style:opacity-0 " +
  "data-ending-style:scale-95 data-ending-style:opacity-0 " +
  "data-ending-style:duration-base-exit data-ending-style:ease-exit";

/** Anchored panel for filters and small forms. Stays in the viewport with no size from the caller. */
export function Popover({
  trigger,
  title,
  align = "start",
  side = "bottom",
  open,
  onOpenChange,
  children,
  ...rest
}: PopoverProps) {
  const level = useOverlayLevel();
  return (
    <BasePopover.Root
      open={open}
      onOpenChange={onOpenChange ? (next) => onOpenChange(next) : undefined}
    >
      <BasePopover.Trigger render={trigger as ReactElement<Record<string, unknown>>} />
      <BasePopover.Portal {...useThemeScopeProps()}>
        <BasePopover.Positioner
          side={side}
          align={align}
          sideOffset={6}
          collisionPadding={8}
          className={floatingLayerClass(level)}
        >
          <BasePopover.Popup className={popupClass} aria-label={rest["aria-label"]}>
            {title ? (
              <BasePopover.Title className="mb-2 text-body font-medium">{title}</BasePopover.Title>
            ) : null}
            {children}
          </BasePopover.Popup>
        </BasePopover.Positioner>
      </BasePopover.Portal>
    </BasePopover.Root>
  );
}
