import { Select as BaseSelect } from "@base-ui/react/select";
import { Check, ChevronsUpDown } from "lucide-react";
import type { ReactNode } from "react";
import { cx } from "../cx";
import {
  controlBorder,
  controlHeight,
  controlPadX,
  controlSurface,
  optionItem,
  popupLayer,
  popupSurface,
  type ControlSize,
} from "./controlStyles";
import { useFieldControl } from "./Field";
import { useThemeScopeProps } from "../overlay/layer";

export interface SelectOption {
  value: string;
  label: ReactNode;
  disabled?: boolean;
}

export interface SelectProps {
  value?: string | null;
  defaultValue?: string | null;
  onValueChange?: (value: string) => void;
  options: SelectOption[];
  placeholder?: string;
  size?: ControlSize;
  disabled?: boolean;
  invalid?: boolean;
  id?: string;
  name?: string;
  "aria-label"?: string;
  className?: string;
}

/**
 * Pick one of six or more. The popup is portalled and sits on the tooltip
 * layer so it stays above and operable inside a dialog.
 */
export function Select({
  value,
  defaultValue,
  onValueChange,
  options,
  placeholder,
  size = "md",
  disabled,
  invalid,
  id,
  name,
  "aria-label": ariaLabel,
  className,
}: SelectProps) {
  const field = useFieldControl();
  const isInvalid = invalid ?? field["aria-invalid"] === true;
  const isDisabled = disabled ?? field.disabled;
  return (
    <BaseSelect.Root
      items={options}
      value={value}
      defaultValue={defaultValue}
      onValueChange={
        onValueChange ? (next) => next !== null && onValueChange(String(next)) : undefined
      }
      disabled={isDisabled}
      required={field.required}
      name={name}
    >
      <BaseSelect.Trigger
        id={id ?? field.id}
        aria-label={ariaLabel}
        aria-labelledby={ariaLabel ? undefined : field.labelId}
        aria-describedby={field["aria-describedby"]}
        aria-invalid={isInvalid || undefined}
        className={cx(
          controlSurface,
          controlBorder(isInvalid),
          controlHeight[size],
          controlPadX[size],
          "cursor-pointer justify-between text-left data-popup-open:bg-hover disabled:cursor-default disabled:opacity-50",
          className,
        )}
      >
        <BaseSelect.Value
          placeholder={placeholder}
          className="min-w-0 flex-1 truncate data-placeholder:text-fg-faint"
        />
        <BaseSelect.Icon className="flex shrink-0 text-fg-subtle">
          <ChevronsUpDown aria-hidden="true" className="size-4" />
        </BaseSelect.Icon>
      </BaseSelect.Trigger>
      <BaseSelect.Portal {...useThemeScopeProps()}>
        <BaseSelect.Positioner sideOffset={4} alignItemWithTrigger={false} className={popupLayer}>
          <BaseSelect.Popup className={popupSurface}>
            <BaseSelect.List className="outline-none">
              {options.map((option) => (
                <BaseSelect.Item
                  key={option.value}
                  value={option.value}
                  disabled={option.disabled}
                  className={optionItem}
                >
                  <BaseSelect.ItemText className="min-w-0 flex-1 truncate">
                    {option.label}
                  </BaseSelect.ItemText>
                  <span className="flex size-4 shrink-0 items-center justify-center">
                    <BaseSelect.ItemIndicator>
                      <Check aria-hidden="true" className="size-4" />
                    </BaseSelect.ItemIndicator>
                  </span>
                </BaseSelect.Item>
              ))}
            </BaseSelect.List>
          </BaseSelect.Popup>
        </BaseSelect.Positioner>
      </BaseSelect.Portal>
    </BaseSelect.Root>
  );
}
