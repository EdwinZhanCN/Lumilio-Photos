// lumilio-ui/controls: form controls on nsh/base parts. A separate entry so
// screens that need none of them do not link their parts (Phase 1 rule).
import {
  Avatar as BaseAvatar,
  Button as BaseButton,
  Checkbox as BaseCheckbox,
  Collapsible as BaseCollapsible,
  Combobox as BaseCombobox,
  Progress as BaseProgress,
  Radio,
  RadioGroup,
  Select as BaseSelect,
  Slider as BaseSlider,
  Switch as BaseSwitch,
  Tab,
  Tabs as BaseTabs,
  Table as BaseTable,
  TableBody as BaseTableBody,
  TableCell as BaseTableCell,
  TableHead as BaseTableHead,
  TableHeader as BaseTableHeader,
  TableRow as BaseTableRow,
  Toggle,
  ToggleGroup as BaseToggleGroup,
} from "nsh/base";
import { context, signal, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { Icon, IconButton, LabelText, type ControlSize } from "./index";
import { follow, motion, motionDuration } from "./motion";

const focusRing = "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";

const controlHeight: Record<ControlSize, string> = {
  sm: "h-7",
  md: "h-8",
  lg: "h-10",
};

export interface Option {
  value: string;
  title: string;
  disabled?: boolean;
  /** A second line under the title (RadioList, Checkbox). */
  description?: string;
  /** Optional count shown beside a Tab's title. */
  count?: number;
}

export function Checkbox(props: {
  label: string;
  description?: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
  disabled?: boolean;
  indeterminate?: boolean;
  invalid?: boolean;
}) {
  return (
    <BaseCheckbox
      accessibilityLabel={props.label}
      checked={props.checked}
      indeterminate={props.indeterminate}
      disabled={props.disabled}
      invalid={props.invalid}
      onChange={({ checked }) => props.onChange(checked)}
      class={`flex-row items-start gap-2 rounded-sm hover:opacity-90 active:opacity-80 ${focusRing} disabled:opacity-50`}
      indicatorClass={`mt-0.5 size-4 items-center justify-center rounded-sm border ${motion.colors} ${
        props.invalid ? "border-danger" : "border-input"
      } bg-bg-raised checked:border-primary checked:bg-primary indeterminate:border-primary indeterminate:bg-primary`}
      indicator={
        <If when={props.indeterminate || props.checked}>
          <View class="text-primary-foreground">
            <Icon name={props.indeterminate ? "lucide/minus" : "lucide/check"} size={12} />
          </View>
        </If>
      }
    >
      <View class="min-w-0 gap-0.5">
        <Text accessibilityElementsHidden class="text-sm text-fg">{props.label}</Text>
        <If when={props.description}>
          <Text accessibilityElementsHidden class="text-xs text-fg-muted">{props.description}</Text>
        </If>
      </View>
    </BaseCheckbox>
  );
}

export function Switch(props: {
  label: string;
  description?: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
  disabled?: boolean;
  /** Keeps the accessible name but draws only the track (a Ledger row names it). */
  hideLabel?: boolean;
}) {
  return (
    <BaseSwitch
      accessibilityLabel={props.label}
      checked={props.checked}
      disabled={props.disabled}
      onChange={({ checked }) => props.onChange(checked)}
      class={`flex-row items-center gap-2 rounded-sm hover:opacity-90 active:opacity-80 ${focusRing} disabled:opacity-50`}
      trackClass={`h-5 w-9 rounded-full p-0.5 bg-border-strong checked:bg-primary ${motion.colors}`}
      thumbClass={`size-4 rounded-full bg-bg-raised checked:translate-x-4 ${motion.transform}`}
    >
      <If when={!props.hideLabel}>
        <View class="min-w-0 gap-0.5">
          <Text accessibilityElementsHidden class="text-sm text-fg">{props.label}</Text>
          <If when={props.description}>
            <Text accessibilityElementsHidden class="text-xs text-fg-muted">{props.description}</Text>
          </If>
        </View>
      </If>
    </BaseSwitch>
  );
}

/** A combobox with a popup of options (not a native <select>, E2E clicks it then the option). */
export function Select(props: {
  label: string;
  options: Option[];
  value: string | null;
  onChange: (value: string | null) => void;
  placeholder?: string;
  disabled?: boolean;
  invalid?: boolean;
  size?: ControlSize;
  testID?: string;
}) {
  const size = () => props.size ?? "md";
  // Read in the trigger, not the body (which runs once), so it follows the value and the language.
  const selected = () => props.options.find((option) => option.value === props.value);
  const title = () => selected()?.title ?? props.placeholder ?? "";
  return (
    <BaseSelect
      accessibilityLabel={props.label}
      items={props.options}
      value={props.value}
      placeholder={props.placeholder}
      disabled={props.disabled}
      testID={props.testID}
      onChange={({ value }) => props.onChange(value)}
      backdropClass="bg-scrim"
      popupClass={`rounded-md border border-border bg-popover p-1 shadow-md ${motion.popup}`}
      popupStartingClass={motion.popupStarting}
      popupEndingClass={motion.popupEnding}
      listClass="max-h-64"
      itemClass={`group flex-row items-center justify-between gap-2 rounded-sm px-2 py-1.5 text-sm text-popover-foreground ${motion.colorsFast} hover:bg-hover active:bg-active focus:bg-hover selected:font-medium disabled:opacity-50`}
      renderItem={(item) => (
        <View class="flex-1 flex-row items-center justify-between gap-2">
          <Text class="text-sm text-popover-foreground">{item.title}</Text>
          <View class="text-fg opacity-0 group-selected:opacity-100">
            <Icon name="lucide/check" size={14} />
          </View>
        </View>
      )}
      trigger={
        <View
          accessibilityState={props.invalid ? { invalid: true } : undefined}
          class={`flex-row items-center justify-between gap-2 rounded-md border bg-bg-raised px-2.5 ${motion.colors} hover:bg-hover active:bg-active ${controlHeight[size()]} ${props.invalid ? "border-danger" : "border-input"} ${focusRing} disabled:opacity-50`}
        >
          <Text class={`min-w-0 flex-1 truncate text-sm ${selected() ? "text-fg" : "text-fg-faint"}`}>{title()}</Text>
          <View class="text-fg-subtle">
            <Icon name="lucide/chevrons-up-down" size={14} />
          </View>
        </View>
      }
    />
  );
}

export function Combobox(props: {
  label: string;
  options: Option[];
  value: string[];
  onChange: (value: string[]) => void;
  placeholder?: string;
  multiple?: boolean;
  disabled?: boolean;
  removeLabel?: (title: string) => string;
}) {
  const chosenOptions = () =>
    props.value
      .map((val) => props.options.find((opt) => opt.value === val))
      .filter((opt): opt is Option => Boolean(opt));
  const remove = (val: string) => props.onChange(props.value.filter((entry) => entry !== val));
  return (
    <BaseCombobox
      accessibilityLabel={props.label}
      items={props.options}
      value={props.value}
      multiple={props.multiple}
      disabled={props.disabled}
      placeholder={props.placeholder}
      onChange={({ value }) => props.onChange(value)}
      class={`min-h-8 flex-row flex-wrap items-center gap-1 rounded-md border border-input bg-bg-raised px-2 py-1 ${motion.colors} focus-within:border-ring disabled:opacity-50`}
      inputClass="min-w-20 flex-1 text-sm text-fg placeholder:text-fg-faint"
      backdropClass="bg-scrim"
      popupClass={`rounded-md border border-border bg-popover p-1 shadow-md ${motion.popup}`}
      popupStartingClass={motion.popupStarting}
      popupEndingClass={motion.popupEnding}
      listClass="max-h-64"
      itemClass={`group flex-row items-center justify-between gap-2 rounded-sm px-2 py-1.5 text-sm text-popover-foreground ${motion.colorsFast} hover:bg-hover active:bg-active focus:bg-hover selected:font-medium disabled:opacity-50`}
      prefix={
        <If when={Boolean(props.multiple && chosenOptions().length > 0)}>
          <View class="flex-row flex-wrap items-center gap-1">
            <Each of={chosenOptions()} key={(option) => option.value}>
              {(option) => (
                <View class="h-6 flex-row items-center gap-1 rounded-sm border border-border bg-bg-sunken pl-2 pr-0.5">
                  <Text class="text-xs text-fg">{option().title}</Text>
                  <IconButton
                    size="sm"
                    tooltip={false}
                    label={props.removeLabel ? props.removeLabel(option().title) : option().title}
                    icon={<Icon name="lucide/x" size={12} />}
                    onPress={() => remove(option().value)}
                  />
                </View>
              )}
            </Each>
          </View>
        </If>
      }
      triggerButton={
        <View class="text-fg-subtle">
          <Icon name="lucide/chevrons-up-down" size={14} />
        </View>
      }
    />
  );
}

/** Tabs that select one of several views; the caller renders the selected one. */
export function Tabs(props: { label: string; options: Option[]; value: string; onChange: (value: string) => void }) {
  // web/'s Tabs: words 20 px apart on a hairline, the selected one in `fg`
  // with an ink underline over the hairline; hover darkens the word, nothing
  // else. A count follows a title only when it is above zero.
  return (
    <BaseTabs
      accessibilityLabel={props.label}
      orientation="horizontal"
      class="flex-row gap-5 border-b border-border"
      indicatorClass="-bottom-px h-0.5 bg-fg"
    >
      <Each of={props.options} key={(option) => option.value}>
        {(option) => (
          <Tab
            accessibilityLabel={(option().count ?? 0) > 0 ? `${option().title} ${option().count}` : option().title}
            selected={option().value === props.value}
            disabled={option().disabled}
            onPress={() => props.onChange(option().value)}
            class={`group h-8 cursor-pointer flex-row items-center gap-1.5 rounded-sm ${focusRing} disabled:cursor-default`}
          >
            <Text
              class={`text-sm font-medium ${motion.colors} ${
                option().disabled ? "text-fg-faint" : option().value === props.value ? "text-fg" : "text-fg-muted group-hover:text-fg"
              }`}
            >
              {option().title}
            </Text>
            <If when={(option().count ?? 0) > 0}>
              <Text class="tabular-nums text-xs text-fg-subtle">{String(option().count)}</Text>
            </If>
          </Tab>
        )}
      </Each>
    </BaseTabs>
  );
}

const segmentedTrackSize = { sm: "h-7", md: "h-8" } as const;

/** A segmented choice of one value (layout, sort direction). */
export function ToggleGroup(props: {
  label: string;
  options: Option[];
  value: string;
  onChange: (value: string) => void;
  size?: "sm" | "md";
}) {
  const size = () => props.size ?? "md";
  return (
    <BaseToggleGroup
      accessibilityLabel={props.label}
      class={`flex-row items-center gap-0.5 self-start rounded-md border border-border bg-bg-sunken p-0.5 ${segmentedTrackSize[size()]}`}
    >
      <Each of={props.options} key={(option) => option.value}>
        {(option) => (
          <Toggle
            accessibilityLabel={option().title}
            pressed={option().value === props.value}
            disabled={option().disabled}
            onChange={() => props.onChange(option().value)}
            class={`self-stretch flex-row items-center justify-center rounded-sm border border-transparent px-2.5 ${motion.colors} hover:bg-hover aria-pressed:border-border aria-pressed:bg-bg-raised active:bg-active ${focusRing} disabled:opacity-50`}
          >
            <Text class={`text-sm font-medium ${option().value === props.value ? "text-fg" : "text-fg-muted"}`}>{option().title}</Text>
          </Toggle>
        )}
      </Each>
    </BaseToggleGroup>
  );
}

export type ProgressTone = "neutral" | "accent";

function normalizeProgress(value: number | undefined, max?: number): number | undefined {
  if (value === undefined || !Number.isFinite(value)) return undefined;
  if (max !== undefined) {
    if (max <= 0) return 0;
    return Math.max(0, Math.min(100, (value / max) * 100));
  }
  const percent = value >= 0 && value <= 1 ? value * 100 : value;
  return Math.max(0, Math.min(100, percent));
}

export function Progress(props: { label: string; value?: number; max?: number; tone?: ProgressTone; /** On a `bg-sunken` surface the track takes the border colour to stay visible. */ onSunken?: boolean }) {
  const tone = () => props.tone ?? "accent";
  const normalized = () => normalizeProgress(props.value, props.max);
  const scale = follow(() => (normalized() === undefined ? 0.35 : normalized()! / 100), { duration: motionDuration.base });
  return (
    <BaseProgress
      accessibilityLabel={props.label}
      value={normalized()}
      indeterminate={normalized() === undefined}
      trackClass={`h-1.5 overflow-hidden rounded-full ${props.onSunken ? "bg-border" : "bg-bg-sunken"}`}
      indicatorClass={`h-1.5 w-full rounded-full ${tone() === "neutral" ? "bg-fg-subtle" : "bg-accent"}`}
      indicatorStyle={{ transform: [{ scaleX: scale }], transformOrigin: "0% 50%" }}
    />
  );
}

/**
 * `onChange` follows every step (a drag's, a key's); `onChangeEnd` comes once
 * when the change is done (the pointer lifted, the key's step taken): what
 * should happen once per gesture (an undo step, a write) goes there.
 */
export function Slider(props: {
  label: string;
  value: number;
  min?: number;
  max?: number;
  step?: number;
  onChange: (value: number) => void;
  onChangeEnd?: (value: number) => void;
}) {
  return (
    <BaseSlider
      accessibilityLabel={props.label}
      value={props.value}
      min={props.min}
      max={props.max}
      step={props.step}
      onChange={({ value }) => props.onChange(Number(value))}
      onChangeEnd={({ value }) => props.onChangeEnd?.(Number(value))}
      trackClass="h-7 justify-center"
      indicatorClass="h-1 rounded-full bg-bg-sunken"
      rangeClass="bg-fg-subtle"
      thumbClass={`size-4 rounded-full border border-border-strong bg-bg-raised ${motion.colors} hover:border-fg ${focusRing}`}
    />
  );
}

export function Avatar(props: { name: string; src?: string; size?: number }) {
  const size = () => props.size ?? 32;
  return (
    <BaseAvatar
      name={props.name}
      src={props.src}
      accessibilityLabel={props.name}
      style={{ width: size(), height: size() }}
      class="items-center justify-center overflow-hidden rounded-full bg-bg-sunken"
      fallbackClass="flex-1 items-center justify-center text-center text-xs font-medium text-fg-muted"
    />
  );
}

/**
 * One of a few options shown side by side (web/'s SegmentedControl): a radio
 * group named by `label`, each option a radio named by its title.
 */
export function SegmentedControl(props: {
  label: string;
  options: Option[];
  value: string;
  onChange: (value: string) => void;
  size?: "sm" | "md";
  disabled?: boolean;
  appearance?: "segmented" | "underline";
}) {
  const size = () => props.size ?? "md";
  const underline = () => props.appearance === "underline";
  return (
    <RadioGroup
      accessibilityLabel={props.label}
      axis="horizontal"
      class={underline() ? "flex-row items-center gap-1 border-b border-border" : `flex-row items-center gap-0.5 self-start rounded-md border border-border bg-bg-sunken p-0.5 ${segmentedTrackSize[size()]} ${props.disabled ? "opacity-50" : ""}`}
    >
      <Each of={props.options} key={(option) => option.value}>
        {(option) => (
          <Radio
            accessibilityLabel={option().title}
            checked={option().value === props.value}
            disabled={props.disabled || option().disabled}
            onChange={({ checked }) => { if (checked) props.onChange(option().value); }}
            class={underline()
              ? `justify-center border-b-2 border-transparent px-2 py-2 hover:bg-hover active:bg-active checked:border-fg ${focusRing} disabled:opacity-50`
              : `self-stretch flex-row items-center justify-center rounded-sm border border-transparent px-2.5 ${motion.colors} hover:bg-hover checked:border-border checked:bg-bg-raised active:bg-active ${focusRing} disabled:opacity-50`}
          >
            <Text class={`text-sm font-medium ${option().value === props.value ? "text-fg" : "text-fg-muted"}`}>{option().title}</Text>
          </Radio>
        )}
      </Each>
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
        <Each of={props.options} key={(option) => option.value}>
          {(option) => (
            <Radio
              accessibilityLabel={option().title}
              checked={option().value === props.value}
              disabled={props.disabled || option().disabled}
              onChange={({ checked }) => { if (checked) props.onChange(option().value); }}
              class={`flex-row items-start gap-3 rounded-md border border-border p-3 ${motion.colors} hover:bg-hover checked:border-accent checked:bg-accent-soft ${focusRing} disabled:opacity-50`}
            >
              <View class={`mt-0.5 size-4 items-center justify-center rounded-full border ${option().value === props.value ? "border-accent" : "border-border-strong"}`}>
                <If when={option().value === props.value}>
                  <View class="size-2 rounded-full bg-accent" />
                </If>
              </View>
              <View class="min-w-0 flex-1 gap-0.5">
                <Text class="text-sm font-medium text-fg">{option().title}</Text>
                <If when={option().description}>
                  <Text class="text-xs text-fg-muted">{option().description}</Text>
                </If>
              </View>
            </Radio>
          )}
        </Each>
      </RadioGroup>
    </View>
  );
}

/** A titled section the user can fold away (web/'s Disclosure). */
export function Disclosure(props: {
  title: string;
  defaultOpen?: boolean;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  children?: JSX.Element;
}) {
  const internal = signal(Boolean(props.defaultOpen));
  const isOpen = () => (props.open !== undefined ? props.open : internal());
  const toggle = () => {
    const next = !isOpen();
    if (props.open === undefined) internal.set(next);
    props.onOpenChange?.(next);
  };
  return (
    <BaseCollapsible
      open={isOpen()}
      reveal
      content={<View class="pt-1.5">{props.children}</View>}
    >
      <BaseButton
        accessibilityLabel={props.title}
        expanded={isOpen()}
        onPress={toggle}
        class={`h-8 flex-row items-center gap-1.5 self-start rounded-md px-1 ${motion.colors} hover:bg-hover ${focusRing}`}
      >
        <View class={`text-fg-subtle ${motion.transform} ${isOpen() ? "rotate-90" : ""}`}>
          <Icon name="lucide/chevron-right" size={14} />
        </View>
        <Text class="text-sm font-medium text-fg">{props.title}</Text>
      </BaseButton>
    </BaseCollapsible>
  );
}

export type TableDensity = "comfortable" | "compact";
export type TableAlign = "left" | "right" | "center";
export type TableSort = "asc" | "desc" | null;

const TableDensityContext = context<() => TableDensity>(() => "comfortable");

const cellAlign: Record<TableAlign, string> = {
  left: "items-start",
  right: "items-end",
  center: "items-center",
};
const textAlign: Record<TableAlign, string> = {
  left: "text-left",
  right: "text-right",
  center: "text-center",
};

/** Rows of facts about entities (web/'s Table). Hairlines between rows, no zebra. */
export function Table(props: { label: string; density?: TableDensity; bare?: boolean; children?: JSX.Element; testID?: string }) {
  return (
    <TableDensityContext.Provider value={() => props.density ?? "comfortable"}>
      <BaseTable
        accessibilityLabel={props.label}
        testID={props.testID}
        class={props.bare ? "w-full" : "w-full overflow-hidden rounded-lg border border-border bg-bg"}
      >
        {props.children}
      </BaseTable>
    </TableDensityContext.Provider>
  );
}

export function TableHead(props: { children?: JSX.Element }) {
  return <BaseTableHeader class="bg-bg-sunken">{props.children}</BaseTableHeader>;
}

export function TableBody(props: { children?: JSX.Element }) {
  return <BaseTableBody>{props.children}</BaseTableBody>;
}

const TableRowPressContext = context<boolean>(false);

/**
 * A table row. With `onPress` the whole row answers (web/'s clickable row): a
 * press layer under the cells takes the press, hover and focus, named by
 * `label`; cells let presses through except those marked `interactive` (a
 * link, a like button, a menu), which keep their own. The row stays a row.
 */
export function TableRow(props: { selected?: boolean; onPress?: () => void; label?: string; header?: boolean; children?: JSX.Element }) {
  const border = () => (props.header ? "" : "border-t border-border");
  const bg = () => (props.selected ? "bg-accent-soft" : "");
  return (
    <BaseTableRow class={`relative flex-row items-center ${border()} ${bg()}`}>
      <If when={props.onPress}>
        <BaseButton
          accessibilityLabel={props.label}
          selected={props.selected}
          onPress={props.onPress}
          class={`absolute inset-0 cursor-pointer ${motion.colors} ${props.selected ? "" : "hover:bg-hover"} active:bg-active ${focusRing}`}
        />
      </If>
      <TableRowPressContext.Provider value={Boolean(props.onPress)}>{props.children}</TableRowPressContext.Provider>
    </BaseTableRow>
  );
}

/** A row across every column in `label` type on `bg-sunken` (web/'s "Disc 2" row of an album). */
export function TableSectionRow(props: { children: string }) {
  return (
    <BaseTableRow class="min-h-8 flex-row items-center border-t border-border bg-bg-sunken px-3">
      <BaseTableCell class="min-w-0 flex-1 justify-center">
        <LabelText role="header">{props.children}</LabelText>
      </BaseTableCell>
    </BaseTableRow>
  );
}

export function TableHeaderCell(props: {
  children: string;
  align?: TableAlign;
  width?: number;
  sort?: TableSort;
  onSort?: () => void;
}) {
  const align = () => props.align ?? "left";
  const boxStyle = () => (props.width ? { width: props.width } : undefined);
  const grow = () => (props.width ? "shrink-0" : "min-w-0 flex-1");
  // web/'s TableHeaderCell: `text-label` (11 px, upper case, tracked) in
  // `fg-subtle`; a sortable head is a button whose arrow keeps its place
  // (an invisible one while unsorted), so the column does not shift.
  return (
    <BaseTableHead
      style={boxStyle()}
      class={`justify-center px-3 py-2 ${grow()} ${cellAlign[align()]}`}
    >
      <If
        when={props.onSort}
        else={<LabelText class={`truncate ${textAlign[align()]}`}>{props.children}</LabelText>}
      >
        <BaseButton
          accessibilityLabel={props.children}
          onPress={props.onSort}
          class={`group cursor-pointer flex-row items-center gap-1 rounded-sm ${align() === "right" ? "flex-row-reverse" : ""} ${focusRing}`}
        >
          <LabelText tone={props.sort ? "fg" : "subtle"} class="group-hover:text-fg">{props.children}</LabelText>
          <View class={props.sort ? "text-fg" : "text-fg-subtle opacity-0"}>
            <Icon name={props.sort === "asc" ? "lucide/chevron-up" : "lucide/chevron-down"} size={12} />
          </View>
        </BaseButton>
      </If>
    </BaseTableHead>
  );
}

export function TableCell(props: {
  children?: JSX.Element | string;
  align?: TableAlign;
  width?: number;
  numeric?: boolean;
  muted?: boolean;
  mono?: boolean;
  zero?: boolean;
  /** Holds its own control (a link, a button): it keeps presses in a pressable row. */
  interactive?: boolean;
}) {
  const density = TableDensityContext();
  const pressableRow = TableRowPressContext();
  const align = () => props.align ?? (props.numeric ? "right" : "left");
  const boxStyle = () => ({
    ...(props.width ? { width: props.width } : {}),
    ...(pressableRow ? { pointerEvents: props.interactive ? ("auto" as const) : ("none" as const) } : {}),
  });
  const grow = () => (props.width ? "shrink-0" : "min-w-0 flex-1");
  // web/'s cells are `h-11` (`h-8` compact) with no vertical padding: a single line keeps the
  // minimum, a name with its caption grows the row only by what it holds.
  const height = () => (density() === "compact" ? "min-h-8 py-1.5" : "min-h-11 py-1.5");
  const tone = () => (props.zero ? "text-fg-faint" : props.muted ? "text-fg-muted" : "text-fg");
  return (
    <BaseTableCell
      style={boxStyle()}
      class={`justify-center px-3 ${grow()} ${height()} ${cellAlign[align()]}`}
    >
      {typeof props.children === "string" ? (
        <Text
          class={`text-sm ${props.numeric ? "tabular-nums" : ""} ${props.mono ? "font-mono text-xs" : ""} ${tone()} ${textAlign[align()]}`}
        >
          {props.children}
        </Text>
      ) : (
        props.children
      )}
    </BaseTableCell>
  );
}
