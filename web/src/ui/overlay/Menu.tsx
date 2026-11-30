import { ContextMenu as BaseContextMenu } from "@base-ui/react/context-menu";
import { Menu as BaseMenu } from "@base-ui/react/menu";
import { Check, ChevronRight } from "lucide-react";
import type { ReactElement, ReactNode } from "react";
import { cx } from "../cx";
import { floatingLayerClass, useOverlayLevel, useThemeScopeProps } from "./layer";

type Side = "top" | "bottom" | "left" | "right";
type Align = "start" | "center" | "end";

const popupClass =
  "min-w-44 max-h-(--available-height) overflow-y-auto rounded-lg border border-border bg-bg-raised p-1 " +
  "text-fg shadow-overlay outline-none origin-(--transform-origin) " +
  "transition-[opacity,transform] duration-base ease-enter " +
  "data-starting-style:scale-95 data-starting-style:opacity-0 " +
  "data-ending-style:scale-95 data-ending-style:opacity-0 " +
  "data-ending-style:duration-base-exit data-ending-style:ease-exit";

const itemClass =
  "flex h-8 w-full cursor-default items-center gap-2 rounded-md px-2 text-left text-body outline-none select-none " +
  "data-highlighted:bg-hover data-disabled:pointer-events-none data-disabled:text-fg-faint " +
  "[&_svg]:size-4 [&_svg]:shrink-0";

export interface MenuProps {
  /** The control that opens the menu, typically a `Button` or `IconButton`. */
  trigger: ReactElement;
  align?: Align;
  side?: Side;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  children: ReactNode;
}

/** A menu of actions. Items are `MenuItem`s; destructive last, after a separator. */
export function Menu({
  trigger,
  align = "start",
  side = "bottom",
  open,
  onOpenChange,
  children,
}: MenuProps) {
  const level = useOverlayLevel();
  return (
    <BaseMenu.Root
      open={open}
      onOpenChange={onOpenChange ? (next) => onOpenChange(next) : undefined}
    >
      <BaseMenu.Trigger render={trigger as ReactElement<Record<string, unknown>>} />
      <BaseMenu.Portal {...useThemeScopeProps()}>
        <BaseMenu.Positioner
          side={side}
          align={align}
          sideOffset={4}
          collisionPadding={8}
          className={floatingLayerClass(level)}
        >
          <BaseMenu.Popup className={popupClass}>{children}</BaseMenu.Popup>
        </BaseMenu.Positioner>
      </BaseMenu.Portal>
    </BaseMenu.Root>
  );
}

export interface ContextMenuProps {
  /** The menu items. */
  content: ReactNode;
  /** The target that opens the menu on right click or long press. */
  children: ReactNode;
  className?: string;
  onOpenChange?: (open: boolean) => void;
}

/** A menu opened by right click or long press on its children. */
export function ContextMenu({ content, children, className, onOpenChange }: ContextMenuProps) {
  const level = useOverlayLevel();
  return (
    <BaseContextMenu.Root onOpenChange={onOpenChange ? (next) => onOpenChange(next) : undefined}>
      <BaseContextMenu.Trigger className={className}>{children}</BaseContextMenu.Trigger>
      <BaseContextMenu.Portal {...useThemeScopeProps()}>
        <BaseContextMenu.Positioner collisionPadding={8} className={floatingLayerClass(level)}>
          <BaseContextMenu.Popup className={popupClass}>{content}</BaseContextMenu.Popup>
        </BaseContextMenu.Positioner>
      </BaseContextMenu.Portal>
    </BaseContextMenu.Root>
  );
}

export interface MenuItemProps {
  icon?: ReactNode;
  onSelect?: () => void;
  disabled?: boolean;
  /** Destructive: drawn in the danger colour. */
  danger?: boolean;
  /** Display only, e.g. "⌘E". */
  shortcut?: string;
  /** Replace the element, e.g. `render={<Link to="/x" />}`. */
  render?: ReactElement;
  className?: string;
  children: ReactNode;
}

function ItemBody({
  icon,
  shortcut,
  children,
}: Pick<MenuItemProps, "icon" | "shortcut" | "children">) {
  return (
    <>
      <span className="flex size-4 shrink-0 items-center justify-center">{icon}</span>
      <span className="min-w-0 flex-1 truncate">{children}</span>
      {shortcut ? <span className="text-caption text-fg-subtle">{shortcut}</span> : null}
    </>
  );
}

export function MenuItem({
  icon,
  onSelect,
  disabled,
  danger,
  shortcut,
  render,
  className,
  children,
}: MenuItemProps) {
  // Base UI keeps disabled items in the arrow-key order. A menu skips them, so
  // a disabled item is drawn as an inert menuitem outside that order.
  if (disabled) {
    return (
      <div
        role="menuitem"
        aria-disabled="true"
        data-disabled=""
        className={cx(itemClass, danger && "text-danger", className)}
      >
        <ItemBody icon={icon} shortcut={shortcut}>
          {children}
        </ItemBody>
      </div>
    );
  }
  return (
    <BaseMenu.Item
      onClick={onSelect ? () => onSelect() : undefined}
      render={render as ReactElement<Record<string, unknown>> | undefined}
      nativeButton={false}
      className={cx(itemClass, danger && "text-danger", className)}
    >
      <ItemBody icon={icon} shortcut={shortcut}>
        {children}
      </ItemBody>
    </BaseMenu.Item>
  );
}

/** A small caption above a group of items. */
export function MenuLabel({ children }: { children: ReactNode }) {
  return (
    <div role="presentation" className="px-2 pt-1.5 pb-1 text-label text-fg-subtle">
      {children}
    </div>
  );
}

export function MenuSeparator() {
  return <BaseMenu.Separator className="my-1 h-px bg-border" />;
}

export interface MenuCheckboxItemProps {
  checked: boolean;
  onCheckedChange: (checked: boolean) => void;
  disabled?: boolean;
  shortcut?: string;
  children: ReactNode;
}

export function MenuCheckboxItem({
  checked,
  onCheckedChange,
  disabled,
  shortcut,
  children,
}: MenuCheckboxItemProps) {
  return (
    <BaseMenu.CheckboxItem
      checked={checked}
      onCheckedChange={(next) => onCheckedChange(next)}
      disabled={disabled}
      className={itemClass}
    >
      <span className="flex size-4 shrink-0 items-center justify-center">
        <BaseMenu.CheckboxItemIndicator>
          <Check />
        </BaseMenu.CheckboxItemIndicator>
      </span>
      <span className="min-w-0 flex-1 truncate">{children}</span>
      {shortcut ? <span className="text-caption text-fg-subtle">{shortcut}</span> : null}
    </BaseMenu.CheckboxItem>
  );
}

export interface MenuRadioGroupProps<T extends string = string> {
  value: T;
  onValueChange: (value: T) => void;
  children: ReactNode;
}

export function MenuRadioGroup<T extends string = string>({
  value,
  onValueChange,
  children,
}: MenuRadioGroupProps<T>) {
  return (
    <BaseMenu.RadioGroup value={value} onValueChange={(next) => onValueChange(next as T)}>
      {children}
    </BaseMenu.RadioGroup>
  );
}

export interface MenuRadioItemProps {
  value: string;
  disabled?: boolean;
  children: ReactNode;
}

export function MenuRadioItem({ value, disabled, children }: MenuRadioItemProps) {
  return (
    <BaseMenu.RadioItem value={value} disabled={disabled} className={itemClass}>
      <span className="flex size-4 shrink-0 items-center justify-center">
        <BaseMenu.RadioItemIndicator>
          <Check />
        </BaseMenu.RadioItemIndicator>
      </span>
      <span className="min-w-0 flex-1 truncate">{children}</span>
    </BaseMenu.RadioItem>
  );
}

export interface MenuSubProps {
  label: string;
  icon?: ReactNode;
  disabled?: boolean;
  children: ReactNode;
}

/** A nested menu: `<MenuSub label="Move to" icon={…}>items</MenuSub>`. */
export function MenuSub({ label, icon, disabled, children }: MenuSubProps) {
  const level = useOverlayLevel();
  return (
    <BaseMenu.SubmenuRoot>
      <BaseMenu.SubmenuTrigger
        label={label}
        disabled={disabled}
        className={cx(itemClass, "data-popup-open:bg-hover")}
      >
        <ItemBody icon={icon}>{label}</ItemBody>
        <ChevronRight className="text-fg-subtle" />
      </BaseMenu.SubmenuTrigger>
      <BaseMenu.Portal {...useThemeScopeProps()}>
        <BaseMenu.Positioner
          sideOffset={2}
          collisionPadding={8}
          className={floatingLayerClass(level)}
        >
          <BaseMenu.Popup className={popupClass}>{children}</BaseMenu.Popup>
        </BaseMenu.Positioner>
      </BaseMenu.Portal>
    </BaseMenu.SubmenuRoot>
  );
}
