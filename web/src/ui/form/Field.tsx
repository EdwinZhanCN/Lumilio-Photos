import { CircleAlert } from "lucide-react";
import { createContext, useContext, useId, useMemo, type ReactNode } from "react";
import { cx } from "../cx";

export interface FieldControlProps {
  id?: string;
  /** Id of the visible label, for composite controls named with `aria-labelledby`. */
  labelId?: string;
  "aria-describedby"?: string;
  "aria-invalid"?: true;
  required?: boolean;
  disabled?: boolean;
}

const FieldContext = createContext<FieldControlProps>({});

/**
 * What a control inside a `Field` receives: id, description, validity,
 * required, and disabled. Outside a `Field` it is empty.
 */
export function useFieldControl(): FieldControlProps {
  return useContext(FieldContext);
}

export interface FieldProps {
  label?: ReactNode;
  /** One sentence under the control. Replaced by `error` while there is one. */
  hint?: ReactNode;
  /** The failure, in words. Sets `aria-invalid` on the control. */
  error?: ReactNode;
  required?: boolean;
  disabled?: boolean;
  orientation?: "vertical" | "horizontal";
  className?: string;
  children: ReactNode;
}

/**
 * Label, control, hint, and error as one unit. The control is wired through
 * context (`useFieldControl`), not by cloning children.
 */
export function Field({
  label,
  hint,
  error,
  required,
  disabled,
  orientation = "vertical",
  className,
  children,
}: FieldProps) {
  const base = useId();
  const id = `${base}-control`;
  const labelId = `${base}-label`;
  const hintId = `${base}-hint`;
  const errorId = `${base}-error`;
  const hasError = error !== undefined && error !== null && error !== false && error !== "";
  const hasHint = !hasError && hint !== undefined && hint !== null && hint !== false && hint !== "";

  const control = useMemo<FieldControlProps>(
    () => ({
      id,
      labelId: label ? labelId : undefined,
      "aria-describedby": hasError ? errorId : hasHint ? hintId : undefined,
      "aria-invalid": hasError ? true : undefined,
      required: required || undefined,
      disabled: disabled || undefined,
    }),
    [id, label, labelId, hasError, errorId, hasHint, hintId, required, disabled],
  );

  const labelNode = label ? (
    <label
      id={labelId}
      htmlFor={id}
      className={cx(
        "text-body font-medium text-fg",
        disabled && "text-fg-faint",
        // The asterisk is generated content: it stays out of the label's accessible name.
        required && "after:ml-0.5 after:font-normal after:text-fg-subtle after:content-['*']",
      )}
    >
      {label}
    </label>
  ) : null;

  const notes = (
    <>
      {hasHint ? (
        <p id={hintId} className="text-caption text-fg-muted">
          {hint}
        </p>
      ) : null}
      {hasError ? (
        <p id={errorId} className="flex items-start gap-1 text-caption text-danger">
          <CircleAlert aria-hidden="true" className="mt-px size-3.5 shrink-0" />
          <span>{error}</span>
        </p>
      ) : null}
    </>
  );

  return (
    <FieldContext.Provider value={control}>
      {orientation === "horizontal" ? (
        <div
          className={cx(
            "grid grid-cols-[minmax(0,12rem)_minmax(0,1fr)] gap-x-4 gap-y-1",
            className,
          )}
        >
          <div className="pt-1.5">{labelNode}</div>
          <div className="flex min-w-0 flex-col gap-1">
            {children}
            {notes}
          </div>
        </div>
      ) : (
        <div className={cx("flex min-w-0 flex-col gap-1", className)}>
          {labelNode}
          {children}
          {notes}
        </div>
      )}
    </FieldContext.Provider>
  );
}
