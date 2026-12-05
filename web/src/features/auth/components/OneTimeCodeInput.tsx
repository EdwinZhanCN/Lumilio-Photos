import { Input, type InputProps } from "@lumilio/ui";

type OneTimeCodeInputProps = Omit<
  InputProps,
  "value" | "onChange" | "type" | "inputMode" | "autoComplete" | "maxLength"
> & {
  value: string;
  onValueChange: (value: string) => void;
  /** Called once with the code when the last digit arrives, typed or pasted. */
  onComplete?: (value: string) => void;
  length?: number;
};

/**
 * One numeric field for a one-time code. Pasting a code with spaces or
 * dashes keeps only its digits, and a full code completes at once.
 */
export function OneTimeCodeInput({
  value,
  onValueChange,
  onComplete,
  length = 6,
  ...rest
}: OneTimeCodeInputProps) {
  return (
    <Input
      {...rest}
      value={value}
      inputMode="numeric"
      autoComplete="one-time-code"
      maxLength={length * 2}
      onChange={(event) => {
        const next = event.target.value.replace(/\D/g, "").slice(0, length);
        onValueChange(next);
        if (next.length === length && next !== value) onComplete?.(next);
      }}
    />
  );
}
