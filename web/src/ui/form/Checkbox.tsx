import { Checkbox as BaseCheckbox } from "@base-ui/react/checkbox";
import { useId, type ReactNode, type Ref } from "react";
import { cx } from "../cx";
import { useFieldControl } from "./Field";

interface CheckboxBase {
  checked?: boolean;
  defaultChecked?: boolean;
  onCheckedChange?: (checked: boolean) => void;
  indeterminate?: boolean;
  description?: ReactNode;
  disabled?: boolean;
  required?: boolean;
  name?: string;
  id?: string;
  className?: string;
  ref?: Ref<HTMLElement>;
}

/** Without a visible `label` the checkbox requires an accessible name. */
export type CheckboxProps = CheckboxBase &
  (
    | { label: ReactNode; "aria-label"?: string }
    | { label?: undefined; "aria-label": string }
    | { label?: undefined; "aria-labelledby": string }
  );

/**
 * A checkbox. The tick is drawn by animating its stroke (DESIGN.md, Feedback:
 * toggling), so the checked state reads without the motion.
 */
export function Checkbox(props: CheckboxProps) {
  const {
    label,
    description,
    onCheckedChange,
    disabled,
    required,
    className,
    id,
    ref,
    indeterminate,
    ...rest
  } = props;
  const field = useFieldControl();
  const base = useId();
  const labelId = `${base}-label`;
  const descriptionId = `${base}-description`;
  const ariaLabel = (props as { "aria-label"?: string })["aria-label"];
  const ariaLabelledBy = (props as { "aria-labelledby"?: string })["aria-labelledby"];

  const describedBy =
    [description ? descriptionId : null, field["aria-describedby"]].filter(Boolean).join(" ") ||
    undefined;

  const box = (
    <BaseCheckbox.Root
      ref={ref}
      id={label ? id : (id ?? field.id)}
      name={rest.name}
      checked={rest.checked}
      defaultChecked={rest.defaultChecked}
      indeterminate={indeterminate}
      onCheckedChange={onCheckedChange ? (next) => onCheckedChange(next) : undefined}
      disabled={disabled ?? field.disabled}
      required={required ?? field.required}
      aria-label={ariaLabel}
      aria-labelledby={
        label ? labelId : (ariaLabelledBy ?? (ariaLabel ? undefined : field.labelId))
      }
      aria-describedby={describedBy}
      aria-invalid={field["aria-invalid"]}
      className={cx(
        "group touch-target relative mt-px grid size-4.5 shrink-0 cursor-pointer place-items-center rounded-sm border-[1.5px] border-border-strong bg-transparent p-0",
        "transition-[background-color,border-color] duration-fast ease-enter",
        "data-checked:border-fg data-checked:bg-fg data-indeterminate:border-fg data-indeterminate:bg-fg",
        "data-disabled:cursor-default data-disabled:opacity-50",
        !label && className,
      )}
    >
      <svg
        viewBox="0 0 12 12"
        aria-hidden="true"
        className="size-3 fill-none stroke-ink-fg stroke-2 [stroke-linecap:round] [stroke-linejoin:round]"
      >
        <path
          d="M2.5 6.2 5 8.7 9.5 3.5"
          className={cx(
            "[stroke-dasharray:16] [stroke-dashoffset:16] transition-[stroke-dashoffset] duration-fast ease-enter",
            "group-data-checked:[stroke-dashoffset:0]",
          )}
        />
        <path
          d="M2.5 6H9.5"
          className={cx(
            "[stroke-dasharray:8] [stroke-dashoffset:8] transition-[stroke-dashoffset] duration-fast ease-enter",
            "group-data-indeterminate:[stroke-dashoffset:0]",
          )}
        />
      </svg>
    </BaseCheckbox.Root>
  );

  if (!label) return box;

  return (
    <label
      className={cx(
        "inline-flex cursor-pointer items-start gap-2 text-body",
        (disabled ?? field.disabled) && "cursor-default",
        className,
      )}
    >
      {box}
      <span className="flex min-w-0 flex-col">
        <span
          id={labelId}
          className={cx("text-fg", (disabled ?? field.disabled) && "text-fg-faint")}
        >
          {label}
        </span>
        {description ? (
          <span id={descriptionId} className="text-caption text-fg-muted">
            {description}
          </span>
        ) : null}
      </span>
    </label>
  );
}
