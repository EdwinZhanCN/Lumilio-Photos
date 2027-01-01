// lumilio-ui/overlays: menus, popovers and dialogs on nsh/base parts, in an
// entry of their own (Phase 1 rule). Names are required (contract 7).
import { ContextMenu as BaseContextMenu, Dialog as BaseDialog, Menu as BaseMenu, MenuItem, MenuSeparator, Popover as BasePopover, Sheet as BaseSheet, Submenu, Tooltip as BaseTooltip } from "nsh/base";
import { cleanup, createAnimatedValue, Easing, Overlay, platform, reduceMotion, Scroll, signal, Text, untracked, View, windowSize } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { Alert, Button, Icon, IconButton, LabelText, UIStringsContext, type IconName } from "./index";
import { motion, motionDuration } from "./motion";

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
  heading?: string;
  icon?: IconName;
}

const isNativeDesktop = () => platform.os === "macos" || platform.os === "windows" || platform.os === "linux";

const modals = signal<(() => boolean)[]>([]);

/** Whether a dialog or a sheet covers the page: a command of the page's own waits until it closes. */
export const modalOpen = () => modals().some((open) => open());

/** Counts a modal for `modalOpen` while the calling component lives. */
function trackModal(open: () => boolean) {
  untracked(() => modals.update((current) => [...current, open]));
  cleanup(() => untracked(() => modals.update((current) => current.filter((other) => other !== open))));
}

const modalBackdrop = () => (isNativeDesktop() ? "bg-transparent" : "bg-scrim");

function menuItems(items: MenuEntry[], onSelect: (id: string) => void): JSX.Element[] {
  return items.flatMap((item) => {
    const row = item.children ? (
      <Submenu
        disabled={item.disabled}
        trigger={
          <MenuItem
            accessibilityLabel={item.label}
            disabled={item.disabled}
            closeOnSelect={false}
            class={`flex-row items-center justify-between gap-4 rounded-sm px-2 py-1.5 ${motion.colorsFast} hover:bg-hover focus:bg-hover active:bg-active disabled:opacity-50`}
          >
            <Text class="text-sm text-popover-foreground">{item.label}</Text>
            <View class="text-fg-subtle">
              <Icon name="lucide/chevron-right" size={14} />
            </View>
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
        class={`flex-row items-center justify-between gap-3 rounded-sm px-2 py-1.5 ${motion.colorsFast} hover:bg-hover focus:bg-hover active:bg-active disabled:opacity-50`}
      >
        <View class="flex-row items-center gap-2">
          <If when={item.icon}>
            <Icon name={item.icon!} />
          </If>
          <Text class={`text-sm ${item.destructive ? "text-danger" : "text-popover-foreground"}`}>{item.label}</Text>
        </View>
        <If when={item.checked}>
          <View class="text-fg">
            <Icon name="lucide/check" size={14} />
          </View>
        </If>
      </MenuItem>
    );
    return [
      ...(item.separatorBefore ? [<MenuSeparator class="my-1 h-px bg-border" />] : []),
      // web/'s MenuLabel: a caption above a group, in label type.
      ...(item.heading ? [<LabelText class="px-2 pb-1 pt-1.5">{item.heading}</LabelText>] : []),
      row,
    ];
  });
}

const popup = `min-w-40 rounded-md border border-border bg-popover p-1 shadow-md ${motion.popup}`;

export function Menu(props: {
  trigger: JSX.Element;
  items: MenuEntry[];
  onSelect: (id: string) => void;
  /** Which edge of the trigger it lines up with (web/'s `align`; `"start"` by default). */
  align?: "start" | "center" | "end";
}) {
  return (
    <BaseMenu trigger={props.trigger} align={props.align} popupClass={popup} popupStartingClass={motion.popupStarting} popupEndingClass={motion.popupEnding} backdropClass={modalBackdrop()}>
      {menuItems(props.items, props.onSelect)}
    </BaseMenu>
  );
}

/** A right-click (or long-press) menu around `children`. */
export function ContextMenu(props: { children: JSX.Element; items: MenuEntry[]; onSelect: (id: string) => void }) {
  return (
    <BaseContextMenu trigger={props.children} popupClass={popup} popupStartingClass={motion.popupStarting} popupEndingClass={motion.popupEnding} backdropClass={modalBackdrop()}>
      {menuItems(props.items, props.onSelect)}
    </BaseContextMenu>
  );
}

export function Popover(props: {
  trigger: JSX.Element;
  children: JSX.Element;
  title?: string;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  align?: "start" | "center" | "end";
  placement?: "top" | "bottom" | "left" | "right";
}) {
  return (
    <BasePopover
      trigger={props.trigger}
      open={props.open ?? null}
      align={props.align}
      placement={props.placement}
      onOpenChange={({ open }) => props.onOpenChange?.(open)}
      popupClass={`${popup} p-3`}
      popupStartingClass={motion.popupStarting}
      popupEndingClass={motion.popupEnding}
    >
      <View class="gap-2">
        <If when={props.title}>
          <Text role="header" accessibilityLevel={3} class="text-sm font-semibold text-popover-foreground">
            {props.title}
          </Text>
        </If>
        {props.children}
      </View>
    </BasePopover>
  );
}

/** A hint on hover for `children`; use `IconButton`'s built-in tooltip for icons. */
export function Tooltip(props: { text: string; children: JSX.Element }) {
  return (
    <View
      tooltip={
        <BaseTooltip delay={400} class="rounded-sm bg-fg px-2 py-1">
          <Text class="text-xs text-bg">{props.text}</Text>
        </BaseTooltip>
      }
    >
      {props.children}
    </View>
  );
}

export type DialogSize = "sm" | "md" | "lg";

// web/'s Dialog widths (`max-w-[400px|520px|720px]`).
const dialogWidth: Record<DialogSize, number> = {
  sm: 400,
  md: 520,
  lg: 720,
};

export interface DialogProps {
  /** Required: the dialog's name (contract 7), shown as its title. */
  title: string;
  open: boolean;
  onClose: () => void;
  /** It went away: closed and done animating out (nsh's dialog `onClose`). */
  onClosed?: () => void;
  description?: string;
  /** Optional step indicator shown above the title (e.g. "Step 1 of 3"). */
  step?: string;
  size?: DialogSize;
  children?: JSX.Element;
  footer?: JSX.Element;
  /** Secondary action anchored to the left edge of the footer. */
  secondaryAction?: JSX.Element;
  /** Inline error banner shown above the footer. */
  error?: string;
  /** The top-right close button's name; the app's `UIStrings.close` by default. It shows whenever the dialog is dismissible, as web/'s. */
  closeLabel?: string;
  /** Whether Escape, backdrop press, and close button may dismiss (default true). */
  dismissible?: boolean;
  role?: "dialog" | "alertdialog";
  /** The body scrolls when taller than the window (default true); false for a body that scrolls itself, such as an asset wall. */
  scrollBody?: boolean;
}

export function Dialog(props: DialogProps) {
  trackModal(() => props.open);
  const strings = UIStringsContext();
  const size = () => props.size ?? "md";
  const dismissible = () => props.dismissible !== false;
  return (
    <BaseDialog
      open={props.open}
      role={props.role}
      animation="fade"
      closeOnEscape={dismissible()}
      closeOnBackdropPress={dismissible()}
      accessibilityLabel={props.title}
      accessibilityDescription={props.description}
      onOpenChange={({ open }) => {
        if (!open) props.onClose();
      }}
      onClose={props.onClosed}
      backdropClass={modalBackdrop()}
      class="m-auto w-full gap-3 rounded-lg border border-border bg-bg-raised p-5 shadow-lg"
      style={{ maxHeight: "85%", maxWidth: dialogWidth[size()] }}
    >
      <View class="flex-row items-start justify-between gap-3">
        <View class="min-w-0 flex-1 gap-1">
          <If when={props.step}>
            <Text class="text-xs text-fg-subtle">{props.step}</Text>
          </If>
          <Text role="header" accessibilityLevel={2} class="text-base font-semibold text-fg">
            {props.title}
          </Text>
          <If when={props.description}>
            <Text class="text-sm text-fg-muted">{props.description}</Text>
          </If>
        </View>
        <If when={dismissible()}>
          <IconButton size="sm" label={props.closeLabel ?? strings().close} icon={<Icon name="lucide/x" size={14} />} onPress={props.onClose} />
        </If>
      </View>
      {/* A body taller than the window scrolls between the title and the
          footer, so the footer's buttons stay in reach. */}
      {props.children && props.scrollBody !== false ? (
        <Scroll class="min-h-0 shrink">
          <View class="gap-3">{props.children}</View>
        </Scroll>
      ) : (
        props.children
      )}
      <If when={props.error}>
        <Alert tone="danger">{props.error}</Alert>
      </If>
      <If when={Boolean(props.footer || props.secondaryAction)}>
        <View class="flex-row items-center justify-end gap-2 pt-2">
          <If when={props.secondaryAction}>
            <View class="mr-auto">{props.secondaryAction}</View>
          </If>
          {props.footer}
        </View>
      </If>
    </BaseDialog>
  );
}

export interface ConfirmDialogProps {
  title: string;
  description?: string;
  open: boolean;
  /** Verb plus object ("Delete 12 assets"). */
  confirmLabel: string;
  cancelLabel: string;
  hideCancel?: boolean;
  destructive?: boolean;
  /** The confirm action is waiting: it spins and the dialog cannot be dismissed. */
  pending?: boolean;
  /** Confirm stays disabled (what the action affects is still loading). */
  confirmDisabled?: boolean;
  /** A localized Problem, shown inside above the buttons. */
  error?: string;
  size?: DialogSize;
  /** What the action affects (an impact preview), between the description and the buttons. */
  children?: JSX.Element;
  /**
   * Runs the action. A promise keeps the dialog open, waiting and not
   * dismissible, until it settles: resolved, the dialog closes; rejected, it
   * stays open for the caller's `error`. Anything else closes it at once.
   */
  onConfirm: () => void | Promise<unknown>;
  onClose: () => void;
}

/** An alert dialog asking to confirm one action (web/'s ConfirmDialog). */
export function ConfirmDialog(props: ConfirmDialogProps) {
  const running = signal(false);
  const waiting = () => running() || Boolean(props.pending);
  const confirm = () => {
    const result = props.onConfirm();
    if (!(result instanceof Promise)) return props.onClose();
    running.set(true);
    result.then(
      () => {
        running.set(false);
        props.onClose();
      },
      () => running.set(false),
    );
  };
  return (
    <Dialog
      role="alertdialog"
      size={props.size ?? "sm"}
      title={props.title}
      description={props.description}
      open={props.open}
      onClose={props.onClose}
      dismissible={!waiting()}
      error={props.error}
      footer={
        <>
          <If when={!props.hideCancel}>
            <Button label={props.cancelLabel} variant="secondary" disabled={waiting()} onPress={props.onClose} />
          </If>
          <Button label={props.confirmLabel} variant={props.destructive ? "danger" : "primary"} pending={waiting()} disabled={props.confirmDisabled} onPress={confirm} />
        </>
      }
    >
      {props.children}
    </Dialog>
  );
}

export function Sheet(props: {
  title: string;
  open: boolean;
  onClose: () => void;
  side?: "left" | "right" | "bottom";
  closeLabel?: string;
  widthClass?: string;
  padded?: boolean;
  hideHeader?: boolean;
  children?: JSX.Element;
}) {
  trackModal(() => props.open);
  return (
    <BaseSheet
      open={props.open}
      side={props.side ?? "right"}
      accessibilityLabel={props.title}
      onOpenChange={({ open }) => {
        if (!open) props.onClose();
      }}
      backdropClass={modalBackdrop()}
      popupClass={`${props.widthClass ?? "w-96"} max-w-full border-border bg-bg-raised shadow-lg ${props.padded === false ? "" : "gap-3 p-5"}`}
    >
      <If when={!props.hideHeader}>
        <View class="flex-row items-center justify-between gap-2">
          <Text role="header" accessibilityLevel={2} class="text-base font-semibold text-fg">
            {props.title}
          </Text>
          <If when={props.closeLabel}>
            <IconButton size="sm" label={props.closeLabel!} icon={<Icon name="lucide/x" size={14} />} onPress={props.onClose} />
          </If>
        </View>
      </If>
      {props.children}
    </BaseSheet>
  );
}

/** Full-window media overlay for public shares and locating an asset.
 * The signed-in viewer shares its layout root with the wall via NavStack. */
export function Lightbox(props: { label: string; onClose: () => void; children?: JSX.Element; testID?: string }) {
  const fade = createAnimatedValue(reduceMotion() ? 1 : 0);
  if (!reduceMotion()) void fade.timing(1, { duration: motionDuration.base(), easing: Easing.out(Easing.cubic) });
  return (
    <Overlay onCancel={props.onClose}>
      <View
        role="dialog"
        accessibilityLabel={props.label}
        testID={props.testID}
        onStartShouldSetResponder={() => true}
        class="bg-media-black text-on-media"
        style={{ width: windowSize().width, height: windowSize().height, opacity: fade }}
      >
        {props.children}
      </View>
    </Overlay>
  );
}

export function FullScreen(props: { label: string; onClose: () => void; children?: JSX.Element; testID?: string }) {
  trackModal(() => true);
  return (
    <BaseDialog
      open
      animation="fade"
      testID={props.testID}
      accessibilityLabel={props.label}
      onOpenChange={({ open }) => {
        if (!open) props.onClose();
      }}
      class="flex-1 bg-media-black text-on-media"
      style={{ width: "100%", height: "100%" }}
    >
      {props.children}
    </BaseDialog>
  );
}
