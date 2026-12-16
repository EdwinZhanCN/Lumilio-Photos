// lumilio-ui/overlays: menus, popovers and dialogs on nsh/base parts, in an
// entry of their own (Phase 1 rule). Names are required (contract 7).
import { ContextMenu as BaseContextMenu, Dialog as BaseDialog, Menu as BaseMenu, MenuItem, MenuSeparator, Popover as BasePopover, Sheet as BaseSheet, Submenu, Tooltip as BaseTooltip } from "nsh/base";
import { Scroll, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { Button } from "./index";

export interface MenuEntry {
  id: string;
  label: string;
  destructive?: boolean;
  disabled?: boolean;
  checked?: boolean;
  /** A submenu: the entry opens these (web/'s MenuSub). */
  children?: MenuEntry[];
  /** A separator line before this entry. */
  separatorBefore?: boolean;
}

function menuItems(items: MenuEntry[], onSelect: (id: string) => void): JSX.Element[] {
  return items.flatMap((item) => {
    const row = item.children ? (
      <Submenu
        disabled={item.disabled}
        trigger={
          <MenuItem accessibilityLabel={item.label} disabled={item.disabled} closeOnSelect={false} class="flex-row items-center justify-between gap-4 rounded-sm px-2 py-1.5">
            <Text class="text-sm text-popover-foreground">{item.label}</Text>
            <Text class="text-xs text-fg-subtle">›</Text>
          </MenuItem>
        }
      >
        {menuItems(item.children, onSelect)}
      </Submenu>
    ) : (
      <MenuItem
        accessibilityLabel={item.label}
        destructive={item.destructive}
        disabled={item.disabled}
        checked={item.checked ?? null}
        onSelect={() => onSelect(item.id)}
        class="rounded-sm px-2 py-1.5"
      >
        <Text class={`text-sm ${item.destructive ? "text-danger" : "text-popover-foreground"}`}>{item.label}</Text>
      </MenuItem>
    );
    return item.separatorBefore ? [<MenuSeparator class="my-1 h-px bg-border" />, row] : [row];
  });
}

const popup = "min-w-40 rounded-md border border-border bg-popover p-1";

export function Menu(props: { trigger: JSX.Element; items: MenuEntry[]; onSelect: (id: string) => void }) {
  return (
    <BaseMenu trigger={props.trigger} popupClass={popup}>
      {menuItems(props.items, props.onSelect)}
    </BaseMenu>
  );
}

/** A right-click (or long-press) menu around `children`. */
export function ContextMenu(props: { children: JSX.Element; items: MenuEntry[]; onSelect: (id: string) => void }) {
  return (
    <BaseContextMenu trigger={props.children} popupClass={popup}>
      {props.items.map((item) => (
        <MenuItem accessibilityLabel={item.label} destructive={item.destructive} disabled={item.disabled} onSelect={() => props.onSelect(item.id)} class="rounded-sm px-2 py-1.5">
          <Text class={`text-sm ${item.destructive ? "text-danger" : "text-popover-foreground"}`}>{item.label}</Text>
        </MenuItem>
      ))}
    </BaseContextMenu>
  );
}

export function Popover(props: { trigger: JSX.Element; children: JSX.Element; open?: boolean; onOpenChange?: (open: boolean) => void }) {
  return (
    <BasePopover trigger={props.trigger} open={props.open ?? null} onOpenChange={({ open }) => props.onOpenChange?.(open)} popupClass={`${popup} p-3`}>
      {props.children}
    </BasePopover>
  );
}

/** A hint on hover for `children`; use `IconButton`'s built-in tooltip for icons. */
export function Tooltip(props: { text: string; children: JSX.Element }) {
  return (
    <View tooltip={<BaseTooltip delay={400} class="rounded-sm bg-fg px-2 py-1"><Text class="text-xs text-bg">{props.text}</Text></BaseTooltip>}>
      {props.children}
    </View>
  );
}

export interface DialogProps {
  /** Required: the dialog's name (contract 7), shown as its title. */
  title: string;
  open: boolean;
  onClose: () => void;
  description?: string;
  children?: JSX.Element;
  footer?: JSX.Element;
  role?: "dialog" | "alertdialog";
  /** The body scrolls when taller than the window (default true); false for a body that scrolls itself, such as an asset wall. */
  scrollBody?: boolean;
}

export function Dialog(props: DialogProps) {
  return (
    <BaseDialog
      open={props.open}
      role={props.role}
      accessibilityLabel={props.title}
      accessibilityDescription={props.description}
      onOpenChange={({ open }) => { if (!open) props.onClose(); }}
      backdropClass="bg-scrim"
      class="m-auto max-h-full w-full max-w-md gap-3 rounded-lg border border-border bg-bg-raised p-5"
    >
      <Text role="header" accessibilityLevel={2} class="text-base font-semibold text-fg">{props.title}</Text>
      {props.description ? <Text class="text-sm text-fg-muted">{props.description}</Text> : null}
      {/* A body taller than the window scrolls between the title and the
          footer, so the footer's buttons stay in reach. */}
      {props.children && props.scrollBody !== false ? (
        <Scroll class="min-h-0 shrink">
          <View class="gap-3">{props.children}</View>
        </Scroll>
      ) : (
        props.children
      )}
      {props.footer ? <View class="flex-row justify-end gap-2 pt-2">{props.footer}</View> : null}
    </BaseDialog>
  );
}

export interface ConfirmDialogProps {
  title: string;
  description?: string;
  open: boolean;
  confirmLabel: string;
  cancelLabel: string;
  destructive?: boolean;
  onConfirm: () => void;
  onClose: () => void;
}

/** An alert dialog asking to confirm one action. */
export function ConfirmDialog(props: ConfirmDialogProps) {
  return (
    <Dialog
      role="alertdialog"
      title={props.title}
      description={props.description}
      open={props.open}
      onClose={props.onClose}
      footer={[
        <Button label={props.cancelLabel} variant="ghost" onPress={props.onClose} />,
        <Button label={props.confirmLabel} variant={props.destructive ? "danger" : "primary"} onPress={() => { props.onConfirm(); props.onClose(); }} />,
      ]}
    />
  );
}

export function Sheet(props: { title: string; open: boolean; onClose: () => void; side?: "left" | "right" | "bottom"; children?: JSX.Element }) {
  return (
    <BaseSheet
      open={props.open}
      side={props.side ?? "right"}
      accessibilityLabel={props.title}
      onOpenChange={({ open }) => { if (!open) props.onClose(); }}
      backdropClass="bg-scrim"
      popupClass="w-96 gap-3 bg-bg-raised p-5"
    >
      <Text role="header" accessibilityLevel={2} class="text-base font-semibold text-fg">{props.title}</Text>
      {props.children}
    </BaseSheet>
  );
}

/**
 * A layer over the whole window on the always-dark media surround (web/'s
 * viewer and Studio workbench): Escape and back close it. Its name is what
 * screen readers announce as the focus enters it.
 */
export function FullScreen(props: { label: string; onClose: () => void; children?: JSX.Element; testID?: string }) {
  return (
    <BaseDialog
      open
      animation="fade"
      testID={props.testID}
      accessibilityLabel={props.label}
      onOpenChange={({ open }) => { if (!open) props.onClose(); }}
      class="flex-1 bg-media-black"
      style={{ width: "100%", height: "100%" }}
    >
      {props.children}
    </BaseDialog>
  );
}
