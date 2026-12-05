import { Eye, EyeOff } from "lucide-react";
import { useState, type ComponentPropsWithRef, type ReactNode } from "react";
import { IconButton } from "../button/IconButton";
import { cx } from "../cx";
import { useUiStrings } from "../strings";
import {
  bareInput,
  controlBorder,
  controlHeight,
  controlPadX,
  controlSurface,
  slotIcon,
  wrapperFocusRing,
  type ControlSize,
} from "./controlStyles";
import { useFieldControl } from "./Field";

export interface InputProps extends Omit<ComponentPropsWithRef<"input">, "size"> {
  /** `sm` 28 px, `md` 32 px, `lg` 40 px (first run only). */
  size?: ControlSize;
  leadingIcon?: ReactNode;
  /** A trailing slot: a shortcut, a unit, a button. */
  trailing?: ReactNode;
  invalid?: boolean;
}

/**
 * A text input. `className` places the outlined control; every other native
 * prop and the `ref` go to the `<input>` inside it.
 */
export function Input({
  size = "md",
  leadingIcon,
  trailing,
  invalid,
  className,
  ref,
  id,
  disabled,
  required,
  ...rest
}: InputProps) {
  const field = useFieldControl();
  const isInvalid = invalid ?? field["aria-invalid"] === true;
  return (
    <div
      className={cx(
        controlSurface,
        controlBorder(isInvalid),
        wrapperFocusRing,
        controlHeight[size],
        controlPadX[size],
        className,
      )}
    >
      {leadingIcon ? <span className={slotIcon}>{leadingIcon}</span> : null}
      <input
        ref={ref}
        id={id ?? field.id}
        disabled={disabled ?? field.disabled}
        required={required ?? field.required}
        aria-invalid={isInvalid || undefined}
        aria-describedby={field["aria-describedby"]}
        {...rest}
        className={bareInput}
      />
      {trailing ? <span className={cx(slotIcon, "gap-1")}>{trailing}</span> : null}
    </div>
  );
}

export interface TextareaProps extends ComponentPropsWithRef<"textarea"> {
  invalid?: boolean;
}

export function Textarea({
  invalid,
  className,
  ref,
  id,
  disabled,
  required,
  rows = 3,
  ...rest
}: TextareaProps) {
  const field = useFieldControl();
  const isInvalid = invalid ?? field["aria-invalid"] === true;
  return (
    <textarea
      ref={ref}
      id={id ?? field.id}
      rows={rows}
      disabled={disabled ?? field.disabled}
      required={required ?? field.required}
      aria-invalid={isInvalid || undefined}
      aria-describedby={field["aria-describedby"]}
      {...rest}
      className={cx(
        "block w-full min-w-0 resize-y rounded-md border bg-bg px-2.5 py-1.5 text-body text-fg",
        "placeholder:text-fg-faint transition-[border-color] duration-fast ease-enter",
        "disabled:cursor-default disabled:opacity-50",
        controlBorder(isInvalid),
        className,
      )}
    />
  );
}

export type PasswordInputProps = Omit<InputProps, "type" | "trailing">;

/** An `Input` with a reveal toggle. */
export function PasswordInput({ size = "md", ...rest }: PasswordInputProps) {
  const strings = useUiStrings();
  const [shown, setShown] = useState(false);
  return (
    <Input
      {...rest}
      size={size}
      type={shown ? "text" : "password"}
      trailing={
        <IconButton
          label={shown ? strings.hidePassword : strings.showPassword}
          icon={shown ? <EyeOff /> : <Eye />}
          size="sm"
          tooltip={false}
          disabled={rest.disabled}
          className="-mr-1.5"
          onClick={() => setShown((value) => !value)}
        />
      }
    />
  );
}
