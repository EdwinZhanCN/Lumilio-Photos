import { Radio } from "@base-ui/react/radio";
import { RadioGroup as BaseRadioGroup } from "@base-ui/react/radio-group";
import type { ReactNode } from "react";
import { cx } from "../cx";
import { useFieldControl } from "./Field";

export interface SegmentedOption {
  value: string;
  label: ReactNode;
  icon?: ReactNode;
}

export interface SegmentedControlProps {
  value?: string;
  defaultValue?: string;
  onValueChange?: (value: string) => void;
  options: SegmentedOption[];
  size?: "sm" | "md";
  disabled?: boolean;
  "aria-label"?: string;
  className?: string;
}

// A finger gets a visibly larger segment: the control is the content here.
const sizeClass = { sm: "h-5.5 pointer-coarse:h-8", md: "h-6.5 pointer-coarse:h-9" } as const;

/**
 * One of up to five always-visible options. Radio-group semantics: arrow keys
 * move and select.
 */
export function SegmentedControl({
  value,
  defaultValue,
  onValueChange,
  options,
  size = "md",
  disabled,
  "aria-label": ariaLabel,
  className,
}: SegmentedControlProps) {
  const field = useFieldControl();
  return (
    <BaseRadioGroup
      value={value}
      defaultValue={defaultValue}
      onValueChange={onValueChange ? (next) => onValueChange(String(next)) : undefined}
      disabled={disabled ?? field.disabled}
      aria-label={ariaLabel}
      aria-labelledby={ariaLabel ? undefined : field.labelId}
      aria-describedby={field["aria-describedby"]}
      className={cx(
        "inline-flex w-fit items-center gap-0.5 rounded-md border border-border bg-bg-sunken p-0.5",
        className,
      )}
    >
      {options.map((option) => (
        <Radio.Root
          key={option.value}
          value={option.value}
          className={cx(
            "inline-flex cursor-pointer items-center gap-1.5 rounded-sm border border-transparent px-2.5 text-body font-medium text-fg-muted select-none",
            "transition-[background-color,color,border-color] duration-fast ease-enter",
            "hover:text-fg data-checked:border-border data-checked:bg-bg-raised data-checked:text-fg",
            "data-disabled:cursor-default data-disabled:opacity-50 [&_svg]:size-4 [&_svg]:shrink-0",
            sizeClass[size],
          )}
        >
          {option.icon}
          {option.label}
        </Radio.Root>
      ))}
    </BaseRadioGroup>
  );
}
