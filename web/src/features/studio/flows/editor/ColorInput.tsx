import React from "react";

type ColorInputProps = {
  value: string;
  disabled?: boolean;
  onChange: (value: string) => void;
  "aria-label": string;
};

/**
 * The browser's own colour well. The design kit has no colour primitive, so
 * this draws only the well itself: a hairline outline on a neutral ground.
 */
export function ColorInput({
  value,
  disabled = false,
  onChange,
  "aria-label": ariaLabel,
}: ColorInputProps): React.JSX.Element {
  return (
    <input
      type="color"
      value={value}
      disabled={disabled}
      onChange={(event) => onChange(event.target.value)}
      aria-label={ariaLabel}
      className="h-7 w-10 cursor-pointer rounded-md border border-border-strong bg-bg p-0.5 disabled:cursor-default disabled:opacity-50"
    />
  );
}
