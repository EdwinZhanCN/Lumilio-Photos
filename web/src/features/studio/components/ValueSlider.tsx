import React, { useCallback } from "react";
import { cx, Input, Slider } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";

type ValueSliderProps = {
  /** Already translated: this component does no key lookup. */
  label: string;
  value: number;
  defaultValue: number;
  min: number;
  max: number;
  step: number;
  unit?: string;
  /** Marks the control as changed from its default. Callers decide what that means. */
  modified?: boolean;
  disabled?: boolean;
  onChange: (value: number) => void;
};

function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value));
}

/**
 * Label, numeric value, and slider track. Double-clicking the row resets it.
 *
 * Shared by the develop sliders, the frame border controls and the text
 * layer controls, which have unrelated value models but the identical
 * interaction, so the widget takes plain numbers and a translated label.
 */
export function ValueSlider({
  label,
  value,
  defaultValue,
  min,
  max,
  step,
  unit,
  modified = false,
  disabled = false,
  onChange,
}: ValueSliderProps): React.JSX.Element {
  const { t } = useI18n();
  const format = (v: number) => (step < 1 ? Number(v.toFixed(2)) : Math.round(v));
  const reset = useCallback(() => onChange(defaultValue), [defaultValue, onChange]);

  return (
    <div
      className="flex flex-col py-1"
      onDoubleClick={reset}
      title={t("studio.develop.hint", { defaultValue: "Double-click to reset" })}
    >
      <div className="flex items-center justify-between gap-2">
        <span
          className={cx(
            "flex min-w-0 items-center gap-1.5 truncate text-body",
            modified ? "font-medium text-fg" : "text-fg-muted",
          )}
        >
          {label}
          {modified ? (
            <span aria-hidden className="size-1.5 shrink-0 rounded-full bg-fg-muted" />
          ) : null}
        </span>
        <div className="flex shrink-0 items-center gap-1">
          <Input
            size="sm"
            type="number"
            value={format(value)}
            min={min}
            max={max}
            step={step}
            disabled={disabled}
            aria-label={label}
            className="w-20 tabular-nums [&_input]:text-right"
            onChange={(event) => {
              const next = parseFloat(event.target.value);
              if (!Number.isNaN(next)) onChange(clamp(next, min, max));
            }}
          />
          {unit ? <span className="w-3 text-caption text-fg-subtle">{unit}</span> : null}
        </div>
      </div>
      <Slider
        min={min}
        max={max}
        step={step}
        value={value}
        disabled={disabled}
        aria-label={label}
        onValueChange={onChange}
      />
    </div>
  );
}
