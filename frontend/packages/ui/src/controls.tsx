// lumilio-ui/controls: form controls on nsh/base parts. A separate entry so
// screens that need none of them do not link their parts (Phase 1 rule).
import {
  Avatar as BaseAvatar,
  Checkbox as BaseCheckbox,
  Combobox as BaseCombobox,
  Progress as BaseProgress,
  Radio,
  RadioGroup,
  Select as BaseSelect,
  Slider as BaseSlider,
  Switch as BaseSwitch,
  Tab,
  Tabs as BaseTabs,
  Toggle,
  ToggleGroup as BaseToggleGroup,
} from "nsh/base";
import { Text, token, View } from "nsh";

export interface Option {
  value: string;
  title: string;
  disabled?: boolean;
  /** A second line under the title (RadioList only). */
  description?: string;
}

export function Checkbox(props: { label: string; checked: boolean; onChange: (checked: boolean) => void; disabled?: boolean; indeterminate?: boolean }) {
  return (
    <View class="flex-row items-center gap-2">
      <BaseCheckbox
        accessibilityLabel={props.label}
        checked={props.checked}
        indeterminate={props.indeterminate}
        disabled={props.disabled}
        onChange={({ checked }) => props.onChange(checked)}
        class="size-4 items-center justify-center rounded-sm border border-input bg-bg-raised"
        checkedStyle={{ backgroundColor: token("primary") }}
        indicatorClass="size-2 rounded-sm bg-primary-foreground"
      />
      <Text accessibilityElementsHidden class="text-sm text-fg">{props.label}</Text>
    </View>
  );
}

export function Switch(props: { label: string; checked: boolean; onChange: (checked: boolean) => void; disabled?: boolean }) {
  return (
    <View class="flex-row items-center gap-2">
      <BaseSwitch
        accessibilityLabel={props.label}
        checked={props.checked}
        disabled={props.disabled}
        onChange={({ checked }) => props.onChange(checked)}
        trackClass={`h-5 w-9 rounded-full ${props.checked ? "bg-primary" : "bg-border-strong"}`}
        thumbClass="size-4 rounded-full bg-bg-raised"
      />
      <Text accessibilityElementsHidden class="text-sm text-fg">{props.label}</Text>
    </View>
  );
}

/** A combobox with a popup of options (not a native <select>, E2E clicks it then the option). */
export function Select(props: { label: string; options: Option[]; value: string | null; onChange: (value: string | null) => void; placeholder?: string; disabled?: boolean; testID?: string }) {
  // Read in the trigger, not the body (which runs once), so it follows the value and the language.
  const title = () => props.options.find((option) => option.value === props.value)?.title ?? props.placeholder ?? "";
  return (
    <BaseSelect
      accessibilityLabel={props.label}
      items={props.options}
      value={props.value}
      placeholder={props.placeholder}
      disabled={props.disabled}
      testID={props.testID}
      onChange={({ value }) => props.onChange(value)}
      popupClass="rounded-md border border-border bg-popover p-1"
      itemClass="rounded-sm px-2 py-1.5 text-sm text-popover-foreground"
      trigger={
        <View class="h-9 flex-row items-center rounded-md border border-input bg-bg-raised px-2.5">
          <Text class="text-sm text-fg">{title()}</Text>
        </View>
      }
    />
  );
}

export function Combobox(props: { label: string; options: Option[]; value: string[]; onChange: (value: string[]) => void; placeholder?: string; multiple?: boolean }) {
  return (
    <BaseCombobox
      accessibilityLabel={props.label}
      items={props.options}
      value={props.value}
      multiple={props.multiple}
      placeholder={props.placeholder}
      onChange={({ value }) => props.onChange(value)}
      popupClass="rounded-md border border-border bg-popover p-1"
      itemClass="rounded-sm px-2 py-1.5 text-sm text-popover-foreground"
    />
  );
}

/** Tabs that select one of several views; the caller renders the selected one. */
export function Tabs(props: { label: string; options: Option[]; value: string; onChange: (value: string) => void }) {
  return (
    <BaseTabs accessibilityLabel={props.label} class="flex-row gap-1 border-b border-border" indicatorClass="h-0.5 bg-primary">
      {props.options.map((option) => (
        <Tab
          accessibilityLabel={option.title}
          selected={option.value === props.value}
          disabled={option.disabled}
          onPress={() => props.onChange(option.value)}
          class="px-3 py-2"
        >
          <Text class={`text-sm ${option.value === props.value ? "font-medium text-fg" : "text-fg-muted"}`}>{option.title}</Text>
        </Tab>
      ))}
    </BaseTabs>
  );
}

/** A segmented choice of one value (layout, sort direction). */
export function ToggleGroup(props: { label: string; options: Option[]; value: string; onChange: (value: string) => void }) {
  return (
    <BaseToggleGroup accessibilityLabel={props.label} class="flex-row rounded-md border border-border p-0.5">
      {props.options.map((option) => (
        <Toggle
          accessibilityLabel={option.title}
          pressed={option.value === props.value}
          disabled={option.disabled}
          onChange={() => props.onChange(option.value)}
          class={`rounded-sm px-2.5 py-1 ${option.value === props.value ? "bg-bg-raised" : ""}`}
        >
          <Text class="text-sm text-fg">{option.title}</Text>
        </Toggle>
      ))}
    </BaseToggleGroup>
  );
}

export function Progress(props: { label: string; value?: number }) {
  return (
    <BaseProgress
      accessibilityLabel={props.label}
      value={props.value}
      indeterminate={props.value === undefined}
      trackClass="h-1.5 rounded-full bg-bg-sunken"
      indicatorClass="h-1.5 rounded-full bg-primary"
    />
  );
}

export function Slider(props: { label: string; value: number; min?: number; max?: number; step?: number; onChange: (value: number) => void }) {
  return (
    <BaseSlider
      accessibilityLabel={props.label}
      value={props.value}
      min={props.min}
      max={props.max}
      step={props.step}
      onChange={({ value }) => props.onChange(Number(value))}
      style={{ height: 20 }}
      trackClass="h-1 rounded-full bg-bg-sunken"
      rangeClass="bg-primary"
      thumbClass="size-4 rounded-full border border-border-strong bg-bg-raised"
    />
  );
}

export function Avatar(props: { name: string; src?: string; size?: number }) {
  const size = props.size ?? 32;
  return (
    <BaseAvatar
      name={props.name}
      src={props.src}
      accessibilityLabel={props.name}
      style={{ width: size, height: size }}
      class="items-center justify-center overflow-hidden rounded-full bg-bg-sunken"
      fallbackClass="text-xs font-medium text-fg-muted"
    />
  );
}

/**
 * One of a few options shown side by side (web/'s SegmentedControl): a radio
 * group named by `label`, each option a radio named by its title.
 */
export function SegmentedControl(props: { label: string; options: Option[]; value: string; onChange: (value: string) => void }) {
  return (
    <RadioGroup accessibilityLabel={props.label} axis="horizontal" class="flex-row self-start rounded-md border border-border p-0.5">
      {props.options.map((option) => (
        <Radio
          accessibilityLabel={option.title}
          checked={option.value === props.value}
          disabled={option.disabled}
          onChange={({ checked }) => { if (checked) props.onChange(option.value); }}
          class={`rounded-sm px-2.5 py-1 ${option.value === props.value ? "bg-bg-raised" : ""}`}
        >
          <Text class={`text-sm ${option.value === props.value ? "font-medium text-fg" : "text-fg-muted"}`}>{option.title}</Text>
        </Radio>
      ))}
    </RadioGroup>
  );
}

/**
 * A vertical radio group with a description per option (web/'s RadioGroup):
 * named by `label`, each option a radio named by its title.
 */
export function RadioList(props: { label: string; options: Option[]; value: string; onChange: (value: string) => void; disabled?: boolean }) {
  return (
    <View class="gap-2">
      <Text class="text-sm font-medium text-fg" accessible={false}>{props.label}</Text>
      <RadioGroup accessibilityLabel={props.label} class="gap-1">
        {props.options.map((option) => (
          <Radio
            accessibilityLabel={option.title}
            checked={option.value === props.value}
            disabled={props.disabled || option.disabled}
            onChange={({ checked }) => { if (checked) props.onChange(option.value); }}
            class={`flex-row items-start gap-3 rounded-md border p-3 ${option.value === props.value ? "border-accent bg-accent-soft" : "border-border"}`}
          >
            <View class={`mt-0.5 size-4 items-center justify-center rounded-full border ${option.value === props.value ? "border-accent" : "border-border-strong"}`}>
              {option.value === props.value ? <View class="size-2 rounded-full bg-accent" /> : null}
            </View>
            <View class="min-w-0 flex-1 gap-0.5">
              <Text class="text-sm font-medium text-fg">{option.title}</Text>
              {option.description ? <Text class="text-xs text-fg-muted">{option.description}</Text> : null}
            </View>
          </Radio>
        ))}
      </RadioGroup>
    </View>
  );
}
