import type { ReactNode } from "react";
import { Dialog } from "./Dialog";

export interface ConfirmDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: ReactNode;
  description?: ReactNode;
  /** Verb plus object, e.g. "Delete 12 assets". */
  confirmLabel: string;
  cancelLabel?: string;
  /** `danger` draws the destructive button; `default` the ink one. */
  tone?: "danger" | "default";
  onConfirm: () => void;
  pending?: boolean;
  error?: ReactNode;
  "aria-label"?: string;
}

/** An alert dialog for an irreversible action. Blocks dismissal while pending. */
export function ConfirmDialog({
  open,
  onOpenChange,
  title,
  description,
  confirmLabel,
  cancelLabel,
  tone = "default",
  onConfirm,
  pending = false,
  error,
  ...rest
}: ConfirmDialogProps) {
  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      role="alertdialog"
      size="sm"
      title={title}
      description={description}
      cancelLabel={cancelLabel}
      error={error}
      dismissible={!pending}
      aria-label={rest["aria-label"]}
      primaryAction={{
        label: confirmLabel,
        onClick: onConfirm,
        pending,
        variant: tone === "danger" ? "danger" : "ink",
      }}
    />
  );
}
