import { Slider as BaseSlider } from "@base-ui/react/slider";
import { cx } from "../cx";
import { wrapperFocusRing } from "./controlStyles";
import { useFieldControl } from "./Field";

export interface SliderProps {
  value?: number;
  defaultValue?: number;
  onValueChange?: (value: number) => void;
  /** Fires once when the pointer is released or a key press settles. */
  onValueCommitted?: (value: number) => void;
  min?: number;
  max?: number;
  step?: number;
  disabled?: boolean;
  "aria-label"?: string;
  className?: string;
}

/**
 * A single-value slider. Neutral by design: the accent is for progress of
 * work, never for a setting.
 */
export function Slider({
  value,
  defaultValue,
  onValueChange,
  onValueCommitted,
  min = 0,
  max = 100,
  step = 1,
  disabled,
  "aria-label": ariaLabel,
  className,
}: SliderProps) {
  const field = useFieldControl();
  return (
    <BaseSlider.Root
      value={value}
      defaultValue={value === undefined ? (defaultValue ?? min) : undefined}
      onValueChange={onValueChange ? (next) => onValueChange(next) : undefined}
      onValueCommitted={onValueCommitted ? (next) => onValueCommitted(next) : undefined}
      min={min}
      max={max}
      step={step}
      disabled={disabled ?? field.disabled}
      className={cx("w-full min-w-24", className)}
    >
      <BaseSlider.Control
        className={cx(
          "flex h-7 w-full cursor-pointer touch-none items-center select-none",
          "data-disabled:cursor-default data-disabled:opacity-50",
        )}
      >
        <BaseSlider.Track className="h-1 w-full rounded-full bg-border">
          <BaseSlider.Indicator className="rounded-full bg-fg-subtle" />
          <BaseSlider.Thumb
            getAriaLabel={ariaLabel ? () => ariaLabel : undefined}
            aria-describedby={field["aria-describedby"]}
            className={cx(
              "size-4 rounded-full border border-border-strong bg-bg-raised",
              wrapperFocusRing,
              "transition-[background-color] duration-fast ease-enter",
              "data-dragging:bg-hover",
            )}
          />
        </BaseSlider.Track>
      </BaseSlider.Control>
    </BaseSlider.Root>
  );
}
