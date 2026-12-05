import { useRef, type ReactNode } from "react";
import { Ban, Check, ShieldAlert, X } from "lucide-react";
import { Button, Spinner } from "../button";
import { cx } from "../cx";
import { Alert } from "../display";
import { Swap, useStaggerIn } from "../spring";
import { RimLight, useBoxRim } from "./RimLight";
import { useAgentStrings } from "./strings";

export type ApprovalState =
  | "pending"
  | "submitting_approval"
  | "submitting_rejection"
  | "committed"
  | "rejected"
  | "failed"
  | "cancelled";

export interface ApprovalCardProps {
  /** The card's heading, a short question ("Confirm action"). */
  heading: string;
  /** What will happen, naming the object and the count. */
  message?: ReactNode;
  state: ApprovalState;
  /** The outcome line once the Server has answered (its receipt), or while it works. */
  outcome?: ReactNode;
  /** The failure, shown inside the card with the retry. */
  error?: ReactNode;
  confirmLabel: string;
  cancelLabel?: string;
  onConfirm: () => void;
  onCancel: () => void;
  /** Extra content between the message and the actions (a preview, a link). */
  children?: ReactNode;
  className?: string;
}

/**
 * A paused consequential action in the panel. While it waits its rim
 * breathes amber, as the island's does; the icon, the actions, and the
 * outcome swap in place as the decision travels to the Server and back, and
 * the card never claims success before the receipt arrives.
 */
export function ApprovalCard({
  heading,
  message,
  state,
  outcome,
  error,
  confirmLabel,
  cancelLabel,
  onConfirm,
  onCancel,
  children,
  className,
}: ApprovalCardProps) {
  const strings = useAgentStrings();
  const boxRef = useRef<HTMLElement>(null);
  const glowRef = useRef<HTMLDivElement>(null);
  const contentRef = useRef<HTMLDivElement>(null);
  const rim = useBoxRim(boxRef, 10);
  useStaggerIn(contentRef, "mount", { from: { opacity: 0, y: 8, blur: 5 }, step: 45, delay: 60 });

  const waiting = state === "pending" || state === "failed";
  const submitting = state === "submitting_approval" || state === "submitting_rejection";
  const footerKey = waiting ? "actions" : submitting ? "busy" : `outcome:${state}`;

  const icon =
    state === "committed" ? (
      <Check className="size-3.5 text-success" />
    ) : state === "rejected" ? (
      <X className="size-3.5 text-fg-muted" />
    ) : state === "cancelled" ? (
      <Ban className="size-3.5 text-fg-subtle" />
    ) : submitting ? (
      <Spinner size={12} label={null} />
    ) : (
      <ShieldAlert className="size-3.5 text-warning" />
    );
  const iconKey = submitting ? "spin" : state === "failed" ? "pending" : state;

  const footer = waiting ? (
    <div className="flex flex-wrap gap-2 pt-1">
      <Button variant="ink" onClick={onConfirm}>
        {confirmLabel}
      </Button>
      <Button variant="outline" onClick={onCancel}>
        {cancelLabel ?? strings.cancel}
      </Button>
    </div>
  ) : outcome ? (
    <p
      role="status"
      className={cx("text-caption", state === "committed" ? "text-fg" : "text-fg-muted")}
    >
      {outcome}
    </p>
  ) : null;

  return (
    <section
      ref={boxRef}
      aria-label={heading}
      className={cx("relative my-3 rounded-lg", className)}
    >
      <RimLight mode={state === "pending" ? "wait" : "off"} glowRef={glowRef} geometry={rim} />
      <div
        aria-hidden
        className={cx(
          "pointer-events-none absolute inset-0 rounded-lg border bg-bg-sunken bg-clip-padding",
          "transition-[border-color] duration-500 ease-[cubic-bezier(0.33,0,0.25,1)]",
          state === "pending" ? "border-transparent" : "border-border-strong",
        )}
      />
      <div ref={contentRef} className="relative flex flex-col gap-2 p-3">
        <div data-stagger className="flex items-center gap-2">
          <span className="inline-flex size-6 shrink-0 items-center justify-center rounded-full border border-border bg-bg">
            <Swap
              swapKey={iconKey}
              variant="icon"
              className="size-4 place-items-center"
              itemClassName="grid place-items-center"
            >
              {icon}
            </Swap>
          </span>
          <h3 className="text-body font-medium">{heading}</h3>
        </div>
        {message ? (
          <div data-stagger className="text-body text-fg">
            {message}
          </div>
        ) : null}
        {children ? <div data-stagger>{children}</div> : null}
        {state === "failed" && error ? <Alert tone="danger">{error}</Alert> : null}
        <div data-stagger>
          <Swap swapKey={footerKey} variant="slot" enterDelay={40}>
            {footer}
          </Swap>
        </div>
      </div>
    </section>
  );
}
