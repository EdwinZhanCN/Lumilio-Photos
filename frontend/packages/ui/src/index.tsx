// lumilio-ui (D4): the only importer of nsh/base controls. Product strings
// arrive as props (contract 6); every interactive control has a role and an
// accessible name, required by its types (contract 7).
import { Input } from "nsh/base";
import { Image, signal, Text, View, type ViewRef } from "nsh";
import type { JSX } from "nsh/jsx-runtime";

import { ICONS, type IconName } from "./icons.generated";

export type { IconName };

export interface IconProps {
  name: IconName;
  /** Points (16 by default). */
  size?: number;
  /** A meaningful icon's name; without one the icon is decorative and hidden. */
  label?: string;
}

const iconSources = new Map<IconName, string>();
const iconSource = (name: IconName) => {
  let src = iconSources.get(name);
  if (!src) {
    src = "data:image/svg+xml;utf8," + encodeURIComponent(ICONS[name]);
    iconSources.set(name, src);
  }
  return src;
};

/** A bundled icon drawn in the current text colour (`tint-current`). */
export function Icon(props: IconProps) {
  const size = props.size ?? 16;
  return (
    <Image
      src={iconSource(props.name)}
      class="tint-current"
      style={{ width: size, height: size }}
      accessibilityLabel={props.label}
      accessibilityElementsHidden={!props.label}
      role={props.label ? "image" : undefined}
    />
  );
}

export type ButtonVariant = "primary" | "secondary" | "ghost" | "danger";
export type ControlSize = "sm" | "md";

const buttonVariant: Record<ButtonVariant, string> = {
  primary: "bg-primary",
  secondary: "bg-bg-raised border border-border-strong",
  ghost: "bg-transparent",
  danger: "bg-destructive",
};
const buttonText: Record<ButtonVariant, string> = {
  primary: "text-primary-foreground",
  secondary: "text-fg",
  ghost: "text-fg",
  danger: "text-destructive-foreground",
};
const buttonSize: Record<ControlSize, string> = { sm: "h-7 px-2.5", md: "h-9 px-3.5" };

export interface ButtonProps {
  /** The visible text, which is also the accessible name. */
  label: string;
  onPress: () => void;
  variant?: ButtonVariant;
  size?: ControlSize;
  disabled?: boolean;
  testID?: string;
  /** A decorative icon before the label (web/'s leadingIcon); tinted as the label. */
  leadingIcon?: IconName;
  /** A toggle button's state (`aria-pressed`); a pressed ghost button is filled. */
  pressed?: boolean;
}

export function Button(props: ButtonProps) {
  const variant = () => props.variant ?? "secondary";
  return (
    <View
      role="button"
      accessibilityLabel={props.label}
      accessibilityState={{ disabled: Boolean(props.disabled), pressed: props.pressed }}
      disabled={props.disabled}
      testID={props.testID}
      onPress={props.onPress}
      class={`flex-row items-center justify-center gap-2 rounded-md ${buttonSize[props.size ?? "md"]} ${buttonVariant[variant()]} ${props.pressed ? "bg-bg-sunken" : ""} disabled:opacity-50`}
      hoverStyle={{ opacity: 0.9 }}
    >
      {props.leadingIcon ? (
        <View class={buttonText[variant()]}>
          <Icon name={props.leadingIcon} />
        </View>
      ) : null}
      <Text class={`text-sm font-medium ${buttonText[variant()]}`}>{props.label}</Text>
    </View>
  );
}

export interface IconButtonProps {
  /** Required: an icon alone has no accessible name (contract 7). */
  label: string;
  icon: JSX.Element;
  onPress: () => void;
  size?: ControlSize;
  disabled?: boolean;
  testID?: string;
  /** A toggle's state (`aria-pressed`). */
  pressed?: boolean;
}

export function IconButton(props: IconButtonProps) {
  return (
    <View
      role="button"
      accessibilityLabel={props.label}
      accessibilityState={{ disabled: Boolean(props.disabled), pressed: props.pressed }}
      disabled={props.disabled}
      testID={props.testID}
      onPress={props.onPress}
      tooltip={<Text>{props.label}</Text>}
      class={`items-center justify-center rounded-md ${props.size === "sm" ? "size-7" : "size-9"} disabled:opacity-50`}
      hoverStyle={{ opacity: 0.8 }}
    >
      {props.icon}
    </View>
  );
}

export interface FieldProps {
  /** The visible label, which also names the input. */
  label: string;
  value: string;
  onChange: (value: string) => void;
  onSubmit?: () => void;
  /** Shown under the input and read after its name. */
  error?: string;
  masked?: boolean;
  autoComplete?: "username" | "current-password" | "new-password" | "one-time-code" | "email" | "off";
  autoFocus?: boolean;
  /** "numeric": a digits keyboard (inputmode=numeric on the web), for codes. */
  inputMode?: "text" | "numeric";
  maxLength?: number;
  placeholder?: string;
  testID?: string;
  /** A note under the input (web/'s Field hint), read after the error. */
  hint?: string;
  disabled?: boolean;
}

export function Field(props: FieldProps) {
  const errorLine = signal<ViewRef | null>(null);
  return (
    <View class="gap-1.5">
      {/* The input carries the name (contract 7); the visible label is hidden
          from assistive technology so the name is read once. nsh still names
          the Text with an aria-label, so E2E finds fields by role and name. */}
      <Text accessibilityElementsHidden class="text-xs font-medium text-fg-muted">{props.label}</Text>
      <View class="h-9 justify-center rounded-md border border-input bg-bg-raised px-2.5 disabled:opacity-50" disabled={props.disabled}>
        <Input
          disabled={props.disabled}
          accessibilityLabel={props.label}
          accessibilityDescribedBy={props.error ? errorLine() : null}
          value={props.value}
          masked={props.masked}
          autoComplete={props.autoComplete}
          autoFocus={props.autoFocus}
          keyboardType={props.inputMode === "numeric" ? "number-pad" : undefined}
          maxLength={props.maxLength}
          placeholder={props.placeholder}
          testID={props.testID}
          onChange={({ value }) => props.onChange(value)}
          onSubmit={() => props.onSubmit?.()}
        />
      </View>
      {props.error ? (
        <Text ref={(node) => errorLine.set(node)} role="alert" class="text-xs text-danger">{props.error}</Text>
      ) : null}
      {props.hint ? <Text class="text-xs text-fg-muted">{props.hint}</Text> : null}
    </View>
  );
}

export interface HeadingProps {
  level: 1 | 2 | 3;
  children: string;
}

const headingClass = { 1: "text-xl font-semibold", 2: "text-base font-semibold", 3: "text-sm font-semibold" };

export function Heading(props: HeadingProps) {
  return (
    <Text role="header" accessibilityLevel={props.level} class={`${headingClass[props.level]} text-fg`}>
      {props.children}
    </Text>
  );
}

// Controls, overlays and the toaster ship as lumilio-ui/controls, /overlays
// and /toast: their shared nsh/base part (540 KB of runtime wasm) would link
// into every chunk that imports this index, used or not (Phase 1).

// ---------------------------------------------------------------------------
// Plain views: no nsh/base parts, so free to import anywhere.

export type BadgeTone = "neutral" | "accent" | "success" | "warning" | "danger";
const badgeTone: Record<BadgeTone, string> = {
  neutral: "bg-bg-sunken text-fg-muted",
  accent: "bg-accent-soft text-accent-text",
  success: "bg-bg-sunken text-success",
  warning: "bg-bg-sunken text-warning",
  danger: "bg-bg-sunken text-danger",
};

export function Badge(props: { children: string; tone?: BadgeTone }) {
  return (
    <View class={`self-start rounded-sm px-1.5 py-0.5 ${badgeTone[props.tone ?? "neutral"].split(" ")[0]}`}>
      <Text class={`text-xs font-medium ${badgeTone[props.tone ?? "neutral"].split(" ")[1]}`}>{props.children}</Text>
    </View>
  );
}

export function Separator(props: { vertical?: boolean }) {
  return <View accessibilityElementsHidden class={props.vertical ? "w-px self-stretch bg-border" : "h-px self-stretch bg-border"} />;
}

/** A raised panel: cards, side panels, popovers' content. */
export function Surface(props: { children?: JSX.Element; padded?: boolean; testID?: string }) {
  return (
    <View testID={props.testID} class={`rounded-lg border border-border bg-bg-raised ${props.padded === false ? "" : "p-4"}`}>
      {props.children}
    </View>
  );
}

export interface ListItemProps {
  title: string;
  description?: string;
  leading?: JSX.Element;
  trailing?: JSX.Element;
  /** Makes the row a button named by its title. */
  onPress?: () => void;
  selected?: boolean;
  testID?: string;
}

export function ListItem(props: ListItemProps) {
  return (
    <View
      role={props.onPress ? "button" : undefined}
      accessibilityLabel={props.onPress ? props.title : undefined}
      accessibilityState={props.onPress ? { selected: Boolean(props.selected) } : undefined}
      onPress={props.onPress}
      testID={props.testID}
      class={`flex-row items-center gap-3 rounded-md px-3 py-2 ${props.selected ? "bg-hover" : ""}`}
      hoverStyle={props.onPress ? { opacity: 0.85 } : undefined}
    >
      {props.leading}
      <View class="flex-1 gap-0.5">
        <Text class="text-sm text-fg">{props.title}</Text>
        {props.description ? <Text class="text-xs text-fg-muted">{props.description}</Text> : null}
      </View>
      {props.trailing}
    </View>
  );
}

/** The empty state every list and page needs: what is missing and what to do. */
export function Empty(props: { title: string; description?: string; action?: JSX.Element; icon?: IconName }) {
  return (
    <View class="items-center gap-2 p-8">
      {props.icon ? <Icon name={props.icon} size={32} /> : null}
      <Text class="text-base font-semibold text-fg">{props.title}</Text>
      {props.description ? <Text class="text-sm text-fg-muted">{props.description}</Text> : null}
      {props.action}
    </View>
  );
}

/** A loading placeholder of a given size. */
export function Skeleton(props: { width?: number; height?: number; round?: boolean }) {
  return (
    <View
      accessibilityElementsHidden
      class={`bg-bg-sunken ${props.round ? "rounded-full" : "rounded-md"}`}
      style={{ width: props.width ?? 120, height: props.height ?? 12 }}
    />
  );
}

/** An indeterminate busy mark with a name for screen readers. */
export function Spinner(props: { label: string; size?: number }) {
  const size = props.size ?? 16;
  return (
    <View
      role="progressbar"
      accessibilityLabel={props.label}
      accessibilityState={{ busy: true }}
      class="animate-spin rounded-full border-2 border-border border-t-accent"
      style={{ width: size, height: size }}
    />
  );
}

export type AlertTone = "neutral" | "warning" | "danger" | "success";
const alertIcon: Record<AlertTone, { name: IconName; class: string }> = {
  neutral: { name: "lucide/info", class: "text-fg-subtle" },
  warning: { name: "lucide/triangle-alert", class: "text-warning" },
  danger: { name: "lucide/circle-alert", class: "text-danger" },
  success: { name: "lucide/circle-check", class: "text-success" },
};

/**
 * A problem or note about one section (web/'s Alert). Text is `fg`; only the
 * icon carries the status colour. Danger and warning are alerts; a note or a
 * success is a polite live region (nsh has no `status` role).
 */
export function Alert(props: { tone?: AlertTone; title?: string; children?: JSX.Element | string | null; action?: JSX.Element; testID?: string }) {
  const tone = () => props.tone ?? "neutral";
  return (
    <View
      testID={props.testID}
      role={tone() === "danger" || tone() === "warning" ? "alert" : undefined}
      accessibilityLiveRegion={tone() === "danger" || tone() === "warning" ? undefined : "polite"}
      class="flex-row items-start gap-3 rounded-lg border border-border bg-bg-sunken p-3"
    >
      <View class={`mt-0.5 ${alertIcon[tone()].class}`}>
        <Icon name={alertIcon[tone()].name} />
      </View>
      <View class="min-w-0 flex-1 gap-0.5">
        {props.title ? <Text class="text-sm font-medium text-fg">{props.title}</Text> : null}
        {typeof props.children === "string" ? <Text class="text-sm text-fg">{props.children}</Text> : (props.children ?? null)}
      </View>
      {props.action ?? null}
    </View>
  );
}

export interface FilterChip {
  key: string;
  label: string;
  onRemove: () => void;
  /** The remove control's name ("Remove filter: Camera X-T5"). */
  removeLabel: string;
}

/** Applied filters as removable chips (web/'s FilterChips); nothing when there are none. */
export function FilterChips(props: { chips: FilterChip[]; clearAllLabel?: string; onClearAll?: () => void }) {
  // Chosen in JSX: the body runs once, the chips change.
  return (
    <>
      {props.chips.length === 0 ? null : (
    <View class="flex-row flex-wrap items-center gap-1.5">
      {props.chips.map((chip) => (
        <View class="h-7 flex-row items-center gap-1 rounded-md border border-border-strong pl-2 pr-1">
          <Text class="text-xs text-fg">{chip.label}</Text>
          <IconButton size="sm" label={chip.removeLabel} icon={<Icon name="lucide/x" size={12} />} onPress={chip.onRemove} />
        </View>
      ))}
      {props.onClearAll && props.clearAllLabel && props.chips.length > 1 ? (
        <Button variant="ghost" size="sm" label={props.clearAllLabel} onPress={props.onClearAll} />
      ) : null}
    </View>
      )}
    </>
  );
}

/**
 * A search box named by `label` (web/'s top-bar island field): the name is
 * its placeholder too; Enter submits.
 */
export function SearchField(props: { label: string; value: string; onChange: (value: string) => void; onSubmit: (value: string) => void; testID?: string; inputRef?: (node: { focus(): void } | null) => void }) {
  return (
    <View class="h-8 flex-row items-center gap-2 rounded-md border border-input bg-bg-raised px-2.5">
      <View class="text-fg-subtle">
        <Icon name="lucide/search" size={14} />
      </View>
      <View class="flex-1">
        <Input
          accessibilityLabel={props.label}
          placeholder={props.label}
          value={props.value}
          testID={props.testID}
          returnKeyType="search"
          ref={props.inputRef as never}
          onChange={({ value }) => props.onChange(value)}
          onSubmit={() => props.onSubmit(props.value)}
        />
      </View>
    </View>
  );
}

/**
 * Replaces a page's header row while items are selected (web/'s
 * SelectionBar): clear, the count, then the bulk actions.
 */
export function SelectionBar(props: { label: string; countLabel: string; clearLabel: string; onClose: () => void; actions?: JSX.Element | null }) {
  return (
    <View role="toolbar" accessibilityLabel={props.label} class="min-h-9 flex-row flex-wrap items-center gap-2">
      <IconButton size="sm" label={props.clearLabel} icon={<Icon name="lucide/x" />} onPress={props.onClose} />
      <Text accessibilityLiveRegion="polite" class="text-sm font-medium text-fg">{props.countLabel}</Text>
      {props.actions ? <View class="ml-auto flex-row flex-wrap items-center gap-1.5">{props.actions}</View> : null}
    </View>
  );
}

/**
 * Several lines edited where they are shown (web/'s Textarea): named by
 * `label`, saved by `onCommit` when the focus leaves it and the text changed.
 */
export function TextArea(props: { label: string; value: string; onCommit: (value: string) => void; placeholder?: string; maxLength?: number; disabled?: boolean; rows?: number }) {
  const draft = signal<string | null>(null);
  return (
    <View class="rounded-md border border-input bg-bg-raised px-2.5 py-1.5 disabled:opacity-50" disabled={props.disabled}>
      <Input
        multiline
        disabled={props.disabled}
        accessibilityLabel={props.label}
        placeholder={props.placeholder}
        maxLength={props.maxLength}
        value={draft() ?? props.value}
        style={{ minHeight: (props.rows ?? 3) * 20 }}
        onChange={({ value }) => draft.set(value)}
        onBlur={() => {
          const next = draft();
          draft.set(null);
          if (next !== null && next !== props.value) props.onCommit(next);
        }}
      />
    </View>
  );
}
