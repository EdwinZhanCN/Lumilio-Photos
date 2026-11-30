import { Radio } from "@base-ui/react/radio";
import { RadioGroup as BaseRadioGroup } from "@base-ui/react/radio-group";
import { useId, type ReactNode } from "react";
import { cx } from "../cx";
import { useFieldControl } from "./Field";

export interface RadioOption {
  value: string;
  label: ReactNode;
  description?: ReactNode;
  disabled?: boolean;
}

export interface RadioGroupProps {
  value?: string;
  defaultValue?: string;
  onValueChange?: (value: string) => void;
  orientation?: "vertical" | "horizontal";
  options: RadioOption[];
  disabled?: boolean;
  name?: string;
  "aria-label"?: string;
  "aria-labelledby"?: string;
  className?: string;
}

/** One of a few always-visible options, each with its own label and sentence. */
export function RadioGroup({
  value,
  defaultValue,
  onValueChange,
  orientation = "vertical",
  options,
  disabled,
  name,
  className,
  "aria-label": ariaLabel,
  "aria-labelledby": ariaLabelledBy,
}: RadioGroupProps) {
  const field = useFieldControl();
  const base = useId();
  return (
    <BaseRadioGroup
      value={value}
      defaultValue={defaultValue}
      onValueChange={onValueChange ? (next) => onValueChange(String(next)) : undefined}
      disabled={disabled ?? field.disabled}
      required={field.required}
      name={name}
      aria-label={ariaLabel}
      aria-labelledby={ariaLabelledBy ?? (ariaLabel ? undefined : field.labelId)}
      aria-describedby={field["aria-describedby"]}
      aria-invalid={field["aria-invalid"]}
      aria-orientation={orientation}
      className={cx(
        "flex gap-2",
        orientation === "vertical" ? "flex-col" : "flex-row flex-wrap gap-x-5",
        className,
      )}
    >
      {options.map((option, index) => {
        const labelId = `${base}-${index}-label`;
        const descriptionId = `${base}-${index}-description`;
        return (
          <label
            key={option.value}
            className={cx(
              "inline-flex cursor-pointer items-start gap-2 text-body",
              option.disabled && "cursor-default",
            )}
          >
            <Radio.Root
              value={option.value}
              disabled={option.disabled}
              aria-labelledby={labelId}
              aria-describedby={option.description ? descriptionId : undefined}
              className={cx(
                "mt-px grid size-4.5 shrink-0 cursor-pointer place-items-center rounded-full border-[1.5px] border-border-strong bg-transparent p-0",
                "transition-[border-color] duration-fast ease-enter",
                "data-checked:border-fg data-disabled:cursor-default data-disabled:opacity-50",
              )}
            >
              <Radio.Indicator
                keepMounted
                className={cx(
                  "size-2 scale-0 rounded-full bg-fg transition-transform duration-fast ease-enter",
                  "data-checked:scale-100",
                )}
              />
            </Radio.Root>
            <span className="flex min-w-0 flex-col">
              <span
                id={labelId}
                className={cx("text-fg", option.disabled && "text-fg-faint")}
              >
                {option.label}
              </span>
              {option.description ? (
                <span id={descriptionId} className="text-caption text-fg-muted">
                  {option.description}
                </span>
              ) : null}
            </span>
          </label>
        );
      })}
    </BaseRadioGroup>
  );
}
