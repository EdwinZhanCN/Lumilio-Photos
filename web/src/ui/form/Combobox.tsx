import { Combobox as BaseCombobox } from "@base-ui/react/combobox";
import { Check, ChevronsUpDown, X } from "lucide-react";
import { useRef } from "react";
import { cx } from "../cx";
import { Spinner } from "../button/Spinner";
import { useUiStrings } from "../strings";
import {
  bareInput,
  controlBorder,
  controlSurface,
  optionItem,
  popupLayer,
  popupSurface,
  slotIcon,
  wrapperFocusRing,
} from "./controlStyles";
import { useFieldControl } from "./Field";
import { useThemeScopeProps } from "../overlay/layer";

export interface ComboboxOption {
  value: string;
  /** Plain text: it is what the list filters on and what a chip shows. */
  label: string;
  disabled?: boolean;
}

interface ComboboxBase {
  options: ComboboxOption[];
  inputValue?: string;
  /**
   * When supplied the caller filters: `options` is shown as given and no
   * client-side filtering runs.
   */
  onInputValueChange?: (inputValue: string) => void;
  /** A search in flight: a spinner takes the trailing slot. */
  loading?: boolean;
  placeholder?: string;
  emptyText?: string;
  disabled?: boolean;
  invalid?: boolean;
  id?: string;
  "aria-label"?: string;
  className?: string;
}

export type ComboboxProps =
  | (ComboboxBase & {
      multiple?: false;
      value?: string | null;
      onValueChange?: (value: string | null) => void;
    })
  | (ComboboxBase & {
      multiple: true;
      value?: string[];
      onValueChange?: (value: string[]) => void;
    });

const chipClass =
  "inline-flex h-5.5 max-w-full items-center gap-1 rounded-sm border border-border bg-bg-sunken pr-0.5 pl-1.5 text-caption text-fg";

/**
 * Pick from a searched list. Single values show in the input; with `multiple`
 * the chosen values are removable chips inside the control.
 */
export function Combobox(props: ComboboxProps) {
  const {
    options,
    inputValue,
    onInputValueChange,
    loading,
    placeholder,
    disabled,
    invalid,
    id,
    className,
    "aria-label": ariaLabel,
  } = props;
  const strings = useUiStrings();
  const field = useFieldControl();
  const anchorRef = useRef<HTMLDivElement | null>(null);
  const known = useRef(new Map<string, ComboboxOption>());
  for (const option of options) known.current.set(option.value, option);
  const resolve = (value: string): ComboboxOption =>
    known.current.get(value) ?? { value, label: value };

  const isInvalid = invalid ?? field["aria-invalid"] === true;
  const isDisabled = disabled ?? field.disabled;
  const emptyText = props.emptyText ?? strings.noResults;

  const common = {
    items: options,
    itemToStringLabel: (item: ComboboxOption) => item.label,
    isItemEqualToValue: (a: ComboboxOption, b: ComboboxOption) => a.value === b.value,
    filter: onInputValueChange ? null : undefined,
    inputValue,
    onInputValueChange: onInputValueChange ? (next: string) => onInputValueChange(next) : undefined,
    disabled: isDisabled,
    required: field.required,
  } as const;

  const input = (
    <BaseCombobox.Input
      id={id ?? field.id}
      placeholder={placeholder}
      aria-label={ariaLabel}
      aria-labelledby={ariaLabel ? undefined : field.labelId}
      aria-describedby={field["aria-describedby"]}
      aria-invalid={isInvalid || undefined}
      className={bareInput}
    />
  );

  const trailing = loading ? (
    <span className={slotIcon}>
      <Spinner />
    </span>
  ) : (
    <BaseCombobox.Trigger
      aria-label={ariaLabel}
      tabIndex={-1}
      className={cx(slotIcon, "cursor-pointer disabled:cursor-default")}
    >
      <ChevronsUpDown aria-hidden="true" />
    </BaseCombobox.Trigger>
  );

  const popup = (
    <BaseCombobox.Portal {...useThemeScopeProps()}>
      <BaseCombobox.Positioner anchor={anchorRef} sideOffset={4} className={popupLayer}>
        <BaseCombobox.Popup className={popupSurface}>
          <BaseCombobox.Empty className="px-2 py-1.5 text-body text-fg-muted empty:hidden">
            {loading ? null : emptyText}
          </BaseCombobox.Empty>
          <BaseCombobox.List className="outline-none">
            {(option: ComboboxOption) => (
              <BaseCombobox.Item
                key={option.value}
                value={option}
                disabled={option.disabled}
                className={optionItem}
              >
                <span className="min-w-0 flex-1 truncate">{option.label}</span>
                <span className="flex size-4 shrink-0 items-center justify-center">
                  <BaseCombobox.ItemIndicator>
                    <Check aria-hidden="true" className="size-4" />
                  </BaseCombobox.ItemIndicator>
                </span>
              </BaseCombobox.Item>
            )}
          </BaseCombobox.List>
        </BaseCombobox.Popup>
      </BaseCombobox.Positioner>
    </BaseCombobox.Portal>
  );

  const shell = cx(controlSurface, controlBorder(isInvalid), wrapperFocusRing, "px-2.5", className);

  if (props.multiple === true) {
    const selected = (props.value ?? []).map(resolve);
    return (
      <BaseCombobox.Root
        {...common}
        multiple
        value={selected}
        onValueChange={
          props.onValueChange
            ? (next: ComboboxOption[]) => props.onValueChange?.(next.map((item) => item.value))
            : undefined
        }
      >
        <BaseCombobox.Chips ref={anchorRef} className={cx(shell, "h-auto min-h-8 flex-wrap py-1")}>
          <BaseCombobox.Value>
            {(chosen: ComboboxOption[]) => (
              <>
                {chosen.map((item) => (
                  <BaseCombobox.Chip key={item.value} className={chipClass} aria-label={item.label}>
                    <span className="truncate">{item.label}</span>
                    <BaseCombobox.ChipRemove
                      aria-label={`${strings.clear} ${item.label}`}
                      className="grid size-4 cursor-pointer place-items-center rounded-sm text-fg-subtle hover:bg-hover hover:text-fg"
                    >
                      <X aria-hidden="true" className="size-3" />
                    </BaseCombobox.ChipRemove>
                  </BaseCombobox.Chip>
                ))}
                {input}
              </>
            )}
          </BaseCombobox.Value>
          {trailing}
        </BaseCombobox.Chips>
        {popup}
      </BaseCombobox.Root>
    );
  }

  const single = props.value === null || props.value === undefined ? null : resolve(props.value);
  return (
    <BaseCombobox.Root
      {...common}
      value={props.value === undefined ? undefined : single}
      onValueChange={
        props.onValueChange
          ? (next: ComboboxOption | null) => props.onValueChange?.(next ? next.value : null)
          : undefined
      }
    >
      <div ref={anchorRef} className={cx(shell, "h-8")}>
        {input}
        {trailing}
      </div>
      {popup}
    </BaseCombobox.Root>
  );
}
