// Its hex colours are image content colours (contract 6): the swatches a colour well offers.
// web/'s Studio panel parts: PanelSection (a foldable, hairline-separated
// section that says when it holds a change), ValueSlider (label, value and
// track; a double click on the label resets it), ColorWell (web/'s ColorInput),
// FieldLabel (a control's visible label, as lumilio-ui Field draws it) and
// TextButton (a ghost button whose accessible name says more than its text).
import { cleanup, context, signal, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import { Field, Pressable } from "lumilio-ui";
import { motion } from "lumilio-ui/motion";
import { Disclosure, Slider } from "lumilio-ui/controls";
import { Popover, Tooltip } from "lumilio-ui/overlays";

/** One foldable section of a Studio panel, hairline-separated from the next. */
export function PanelSection(props: { title: string; modified?: boolean; defaultOpen?: boolean; last?: boolean; children?: JSX.Element }) {
  return (
    <View class={`relative ${props.last ? "" : "border-b border-border pb-3"}`}>
      <Disclosure title={props.title} defaultOpen={props.defaultOpen}>
        {props.children}
      </Disclosure>
      {/* web/ puts "Changed" after the title inside the trigger; lumilio-ui's
          Disclosure takes a string title, so it sits at the row's end. */}
      <If when={props.modified}>
        <View class="absolute right-0 top-0 h-8 justify-center">
          <Text class="text-xs text-fg-subtle">{t("studio.panel.modified")}</Text>
        </View>
      </If>
    </View>
  );
}

/** A control's visible label, drawn as lumilio-ui Field draws its own (the control carries the name). */
export function FieldLabel(props: { children: string }) {
  return (
    <Text accessibilityElementsHidden class="text-xs font-medium text-fg-muted">
      {props.children}
    </Text>
  );
}

/**
 * A slider gesture in Studio's history (StudioPage provides it): the drag's
 * first change opens it (`hold`), so the history keeps one step for the whole
 * drag, and the Slider's `onChangeEnd` closes it (`release`). Outside Studio
 * every change is its own step.
 */
export const EditGesture = context<{ hold(): void; release(): void }>({ hold() {}, release() {} });

/**
 * Label, value and track (web/'s ValueSlider). The label is medium `fg` with
 * a dot while the value differs from its default; double-clicking the label
 * row resets it. The value is read out as text: the track carries the name.
 */
export function ValueSlider(props: {
  label: string;
  value: number;
  defaultValue: number;
  min: number;
  max: number;
  step: number;
  unit?: string;
  modified: boolean;
  onChange: (value: number) => void;
}) {
  const shown = () => (props.step < 1 ? props.value.toFixed(2) : String(Math.round(props.value)));
  const gesture = EditGesture();
  // A slider taken away mid-drag never ends its gesture.
  cleanup(() => gesture.release());
  return (
    <View class="py-1">
      <Tooltip text={t("studio.develop.hint")}>
      <View
        focusable={false}
        class="flex-row items-center justify-between gap-2"
        onPressUp={(event) => {
          if (event.clickCount === 2) props.onChange(props.defaultValue);
        }}
      >
        <View class="min-w-0 flex-1 flex-row items-center gap-1.5">
          <Text class={`truncate text-sm ${props.modified ? "font-medium text-fg" : "text-fg-muted"}`}>{props.label}</Text>
          <If when={props.modified}>
            <View accessibilityElementsHidden class="size-1.5 shrink-0 rounded-full bg-fg-muted" />
          </If>
        </View>
        <View class="shrink-0 flex-row items-center gap-1">
          <Text class="tabular-nums text-sm text-fg">{shown()}</Text>
          <If when={props.unit}>
            <Text class="w-3 text-xs text-fg-subtle">{props.unit!}</Text>
          </If>
        </View>
      </View>
      </Tooltip>
      <Slider
        label={props.label}
        value={props.value}
        min={props.min}
        max={props.max}
        step={props.step}
        onChange={(value) => {
          gesture.hold();
          props.onChange(value);
        }}
        onChangeEnd={() => gesture.release()}
      />
    </View>
  );
}

/** A label and its colour well on one row (web/'s ColorRow). */
export function ColorRow(props: { label: string; children?: JSX.Element }) {
  return (
    <View class="flex-row items-center justify-between gap-2 py-1">
      <Text class="text-sm text-fg-muted">{props.label}</Text>
      <View class="flex-row items-center gap-1">{props.children}</View>
    </View>
  );
}

const SWATCHES = ["#ffffff", "#f2efe9", "#d4d4d4", "#8a8a8a", "#2b2b2b", "#000000", "#f5d76e", "#c9a227", "#e74c3c", "#3498db"];
const HEX = /^#[0-9a-fA-F]{6}$/;

/**
 * web/'s ColorInput: a colour well (a hairline outline on a neutral ground)
 * whose popover offers swatches and the colour as hex. nsh has no browser
 * colour dialog in lumilio-ui, so any colour is typed rather than picked.
 */
export function ColorWell(props: { label: string; value: string; onChange: (color: string) => void }) {
  const open = signal(false);
  const draft = signal<string | null>(null);
  return (
    <Popover
      open={open()}
      onOpenChange={(next) => {
        open.set(next);
        draft.set(null);
      }}
      align="end"
      trigger={
        <Pressable
          label={props.label}
          expanded={open()}
          hasPopup
          onPress={() => undefined}
          class={`h-7 w-10 rounded-md border border-border-strong bg-bg p-0.5 ${motion.colors} hover:bg-hover`}
        >
          <View class="flex-1 rounded-sm" style={{ backgroundColor: props.value }} />
        </Pressable>
      }
    >
      <View class="w-56 gap-3">
        <View class="flex-row flex-wrap gap-1.5">
          {SWATCHES.map((color) => (
            <Pressable
              label={color}
              pressed={props.value.toLowerCase() === color}
              onPress={() => {
                props.onChange(color);
                open.set(false);
              }}
              class={`size-7 rounded-md border p-0.5 ${props.value.toLowerCase() === color ? "border-accent" : "border-border-strong"}`}
            >
              <View class="flex-1 rounded-sm" style={{ backgroundColor: color }} />
            </Pressable>
          ))}
        </View>
        <Field
          label={props.label}
          size="sm"
          value={draft() ?? props.value}
          onChange={(value) => {
            const next = value.trim().startsWith("#") ? value.trim() : `#${value.trim()}`;
            draft.set(value);
            if (HEX.test(next)) props.onChange(next.toLowerCase());
          }}
          onSubmit={() => open.set(false)}
        />
      </View>
    </Popover>
  );
}

/**
 * A ghost `sm` button whose visible text is shorter than its accessible name
 * ("Reset", named "Reset all adjustments"; "Fit", named "Fit to screen"), as
 * web/'s `aria-label` on a Button. lumilio-ui's Button names itself by its text.
 */
export function TextButton(props: { label: string; text: string; disabled?: boolean; minWidth?: number; onPress: () => void }) {
  return (
    <Pressable
      label={props.label}
      disabled={props.disabled}
      onPress={props.onPress}
      class={`group h-7 flex-row items-center justify-center rounded-md border border-transparent px-2.5 ${motion.colors} hover:bg-hover active:bg-active`}
      style={props.minWidth ? { minWidth: props.minWidth } : undefined}
    >
      <Text class="tabular-nums text-sm font-medium text-fg-muted group-hover:text-fg">{props.text}</Text>
    </Pressable>
  );
}
