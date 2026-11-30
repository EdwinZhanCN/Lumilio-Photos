import { Switch as BaseSwitch } from "@base-ui/react/switch";
import { useId, type ReactNode, type Ref } from "react";
import { cx } from "../cx";
import { useFieldControl } from "./Field";

interface SwitchBase {
  checked?: boolean;
  defaultChecked?: boolean;
  onCheckedChange?: (checked: boolean) => void;
  description?: ReactNode;
  disabled?: boolean;
  required?: boolean;
  name?: string;
  id?: string;
  className?: string;
  ref?: Ref<HTMLElement>;
}

/** Without a visible `label` the switch requires an accessible name. */
export type SwitchProps = SwitchBase &
  (
    | { label: ReactNode; "aria-label"?: string }
    | { label?: undefined; "aria-label": string }
    | { label?: undefined; "aria-labelledby": string }
  );

/** A switch for a setting that applies at once. The thumb slides on toggle. */
export function Switch(props: SwitchProps) {
  const { label, description, onCheckedChange, disabled, required, className, id, ref, ...rest } =
    props;
  const field = useFieldControl();
  const base = useId();
  const labelId = `${base}-label`;
  const descriptionId = `${base}-description`;
  const ariaLabel = (props as { "aria-label"?: string })["aria-label"];
  const ariaLabelledBy = (props as { "aria-labelledby"?: string })["aria-labelledby"];
  const describedBy =
    [description ? descriptionId : null, field["aria-describedby"]].filter(Boolean).join(" ") ||
    undefined;
  const isDisabled = disabled ?? field.disabled;

  const track = (
    <BaseSwitch.Root
      ref={ref}
      id={label ? id : (id ?? field.id)}
      name={rest.name}
      checked={rest.checked}
      defaultChecked={rest.defaultChecked}
      onCheckedChange={onCheckedChange ? (next) => onCheckedChange(next) : undefined}
      disabled={isDisabled}
      required={required ?? field.required}
      aria-label={ariaLabel}
      aria-labelledby={
        label ? labelId : (ariaLabelledBy ?? (ariaLabel ? undefined : field.labelId))
      }
      aria-describedby={describedBy}
      className={cx(
        "touch-target relative mt-px inline-flex h-5 w-9 shrink-0 cursor-pointer items-center rounded-full bg-border-strong p-0",
        "transition-[background-color] duration-fast ease-enter",
        "data-checked:bg-fg data-disabled:cursor-default data-disabled:opacity-50",
        !label && className,
      )}
    >
      <BaseSwitch.Thumb
        className={cx(
          "ml-0.5 size-4 rounded-full bg-bg-raised",
          "transition-transform duration-fast ease-enter",
          "data-checked:translate-x-4",
        )}
      />
    </BaseSwitch.Root>
  );

  if (!label) return track;

  return (
    <label
      className={cx(
        "inline-flex cursor-pointer items-start gap-2.5 text-body",
        isDisabled && "cursor-default",
        className,
      )}
    >
      {track}
      <span className="flex min-w-0 flex-col">
        <span id={labelId} className={cx("text-fg", isDisabled && "text-fg-faint")}>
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
