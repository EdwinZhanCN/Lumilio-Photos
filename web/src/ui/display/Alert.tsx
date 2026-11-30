import { CircleAlert, CircleCheck, Info, TriangleAlert, X } from "lucide-react";
import type { ComponentPropsWithRef, ReactNode } from "react";
import { IconButton } from "../button/IconButton";
import { cx } from "../cx";
import { useUiStrings } from "../strings";

export type AlertTone = "neutral" | "warning" | "danger" | "success";

export interface AlertProps extends Omit<ComponentPropsWithRef<"div">, "title"> {
  tone?: AlertTone;
  title?: ReactNode;
  /** A button or link on the trailing edge. */
  action?: ReactNode;
  onDismiss?: () => void;
}

const icons = {
  neutral: Info,
  warning: TriangleAlert,
  danger: CircleAlert,
  success: CircleCheck,
} as const;

const iconClass: Record<AlertTone, string> = {
  neutral: "text-fg-subtle",
  warning: "text-warning",
  danger: "text-danger",
  success: "text-success",
};

/** A problem or note about one section. Text is `fg`; only the icon carries the status colour. */
export function Alert({
  tone = "neutral",
  title,
  action,
  onDismiss,
  className,
  children,
  ...rest
}: AlertProps) {
  const strings = useUiStrings();
  const Icon = icons[tone];
  return (
    <div
      role={tone === "danger" || tone === "warning" ? "alert" : "status"}
      data-tone={tone}
      className={cx(
        "flex items-start gap-3 rounded-lg border border-border bg-bg-sunken p-3 text-body text-fg",
        className,
      )}
      {...rest}
    >
      <Icon aria-hidden className={cx("mt-0.5 size-4 shrink-0", iconClass[tone])} />
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        {title ? <div className="font-medium">{title}</div> : null}
        {children ? <div>{children}</div> : null}
      </div>
      {action ? <div className="shrink-0">{action}</div> : null}
      {onDismiss ? (
        <IconButton
          label={strings.close}
          icon={<X />}
          size="sm"
          variant="ghost"
          tooltip={false}
          className="-my-1 -mr-1"
          onClick={onDismiss}
        />
      ) : null}
    </div>
  );
}
