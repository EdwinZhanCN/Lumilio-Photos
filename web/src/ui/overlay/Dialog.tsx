import { Dialog as BaseDialog } from "@base-ui/react/dialog";
import { X } from "lucide-react";
import type { ReactNode, RefObject } from "react";
import { Button, IconButton } from "../button";
import { useUiStrings } from "../strings";
import {
  OverlayLayer,
  modalLayerClass,
  useLayerStack,
  useOverlayLevel,
  useThemeScopeProps,
} from "./layer";

export type DialogSize = "sm" | "md" | "lg";

export interface DialogAction {
  label: string;
  onClick?: () => void;
  pending?: boolean;
  disabled?: boolean;
}

export interface DialogPrimaryAction extends DialogAction {
  variant?: "ink" | "danger";
  /** Id of a form in the body: the button submits it. */
  form?: string;
  type?: "button" | "submit";
}

export interface DialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: ReactNode;
  description?: ReactNode;
  size?: DialogSize;
  /** A stepped flow: shown as a caption above the title. */
  step?: { current: number; total: number };
  primaryAction?: DialogPrimaryAction;
  /** Left of Cancel. */
  secondaryAction?: DialogAction;
  cancelLabel?: string;
  hideCancel?: boolean;
  /** A failure, shown inside above the footer. */
  error?: ReactNode;
  /** `false` blocks Escape, backdrop click, and the Close button. */
  dismissible?: boolean;
  initialFocus?:
    | boolean
    | RefObject<HTMLElement | null>
    | (() => HTMLElement | boolean | null | void);
  /** Required when `title` is not a string. */
  "aria-label"?: string;
  /** `alertdialog` also ignores backdrop clicks. Used by `ConfirmDialog`. */
  role?: "dialog" | "alertdialog";
  children?: ReactNode;
}

const sizeClass: Record<DialogSize, string> = {
  sm: "max-w-[400px]",
  md: "max-w-[520px]",
  lg: "max-w-[720px]",
};

const motion =
  "transition-[opacity,transform] duration-slow ease-enter " +
  "data-ending-style:duration-slow-exit data-ending-style:ease-exit";

const backdropClass = `fixed inset-0 bg-scrim ${motion} data-starting-style:opacity-0 data-ending-style:opacity-0`;

const popupClass =
  "relative flex max-h-[calc(100dvh-2rem)] w-full flex-col rounded-lg bg-bg-raised text-fg shadow-modal outline-none " +
  `${motion} origin-center data-starting-style:scale-95 data-starting-style:opacity-0 ` +
  "data-ending-style:scale-95 data-ending-style:opacity-0";

/**
 * Base UI's dialog under `z-modal`. Children mount only while open; focus
 * moves in and returns to the opener; only the topmost layer closes on
 * Escape; a pending primary action blocks every way out.
 */
export function Dialog({
  open,
  onOpenChange,
  title,
  description,
  size = "md",
  step,
  primaryAction,
  secondaryAction,
  cancelLabel,
  hideCancel = false,
  error,
  dismissible = true,
  initialFocus,
  role = "dialog",
  children,
  ...rest
}: DialogProps) {
  const strings = useUiStrings();
  const level = useOverlayLevel();
  const isTop = useLayerStack(open);
  const canDismiss = dismissible && !primaryAction?.pending;
  const layer = modalLayerClass(level);
  const hasFooter = Boolean(primaryAction || secondaryAction || !hideCancel);

  return (
    <BaseDialog.Root
      open={open}
      disablePointerDismissal={role === "alertdialog"}
      onOpenChange={(next, details) => {
        if (!next) {
          if (!canDismiss) return;
          if ((details.reason === "escape-key" || details.reason === "outside-press") && !isTop()) {
            return;
          }
        }
        onOpenChange(next);
      }}
    >
      <BaseDialog.Portal {...useThemeScopeProps()}>
        <BaseDialog.Backdrop className={`${backdropClass} ${layer}`} />
        <BaseDialog.Viewport
          className={`fixed inset-0 flex items-center justify-center p-4 ${layer}`}
        >
          <BaseDialog.Popup
            role={role}
            initialFocus={initialFocus as BaseDialog.Popup.Props["initialFocus"]}
            aria-label={rest["aria-label"]}
            className={`${popupClass} ${sizeClass[size]}`}
          >
            <OverlayLayer level={level === "lightbox" ? "lightbox" : "modal"}>
              <header className="flex flex-col gap-1 px-5 pt-5 pr-14">
                {step ? (
                  <p className="text-caption text-fg-subtle">
                    {strings.stepOf(step.current, step.total)}
                  </p>
                ) : null}
                <BaseDialog.Title className="text-title">{title}</BaseDialog.Title>
                {description ? (
                  <BaseDialog.Description className="text-body text-fg-muted">
                    {description}
                  </BaseDialog.Description>
                ) : null}
              </header>
              <div className="min-h-0 flex-1 overflow-y-auto px-5 py-4">{children}</div>
              {error ? <div className="px-5 pb-4">{error}</div> : null}
              {hasFooter ? (
                <footer className="flex items-center gap-2 px-5 pb-5">
                  {secondaryAction ? (
                    <Button
                      onClick={secondaryAction.onClick}
                      pending={secondaryAction.pending}
                      disabled={secondaryAction.disabled}
                    >
                      {secondaryAction.label}
                    </Button>
                  ) : null}
                  <div className="ml-auto flex items-center gap-2">
                    {hideCancel ? null : (
                      <Button disabled={!canDismiss} onClick={() => onOpenChange(false)}>
                        {cancelLabel ?? strings.cancel}
                      </Button>
                    )}
                    {primaryAction ? (
                      <Button
                        variant={primaryAction.variant ?? "ink"}
                        type={primaryAction.type ?? (primaryAction.form ? "submit" : "button")}
                        form={primaryAction.form}
                        pending={primaryAction.pending}
                        disabled={primaryAction.disabled}
                        onClick={primaryAction.onClick}
                      >
                        {primaryAction.label}
                      </Button>
                    ) : null}
                  </div>
                </footer>
              ) : null}
              {dismissible ? (
                <BaseDialog.Close
                  disabled={!canDismiss}
                  render={
                    <IconButton
                      label={strings.close}
                      icon={<X />}
                      tooltip={false}
                      className="absolute top-3 right-3"
                    />
                  }
                />
              ) : null}
            </OverlayLayer>
          </BaseDialog.Popup>
        </BaseDialog.Viewport>
      </BaseDialog.Portal>
    </BaseDialog.Root>
  );
}
