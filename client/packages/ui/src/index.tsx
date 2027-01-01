// lumilio-ui (D4): the only importer of nsh/base controls. Product strings
// arrive as props (contract 6); every interactive control has a role and an
// accessible name, required by its types (contract 7).
import { compositionGuard } from "./composition";
import { Button as BaseButton, Input, Link as BaseLink } from "nsh/base";
import { context, Image, locale, signal, Text, token, View, type Accessor, type InputRef, type StyleProp, type TextStyle, type ViewRef, type ViewStyle } from "nsh";
import type { JSX } from "nsh/jsx-runtime";

import { ICONS, type IconName } from "./icons.generated";
import { headingFace } from "./look";
import { motion } from "./motion";

export type { IconName };
export { headingFace, isLumi, look, partClass, type Look, type Part } from "./look";
export { lumiArt, pileArt, printsArt, type TilePart } from "./lumiArt";

export interface IconProps {
  name: IconName;
  /** Points (16 by default). */
  size?: number;
  /** A meaningful icon's name; without one the icon is decorative and hidden. */
  label?: string;
  /** Optional semantic text-colour class (for example `text-fg-muted`). */
  class?: string;
  /** A line icon filled with its colour too (web/'s `fill-current`: a liked heart, a rated star). */
  filled?: boolean;
}

const iconSources = new Map<string, string>();
const iconSource = (name: IconName, filled = false) => {
  const key = filled ? `${name}:filled` : name;
  let src = iconSources.get(key);
  if (!src) {
    const svg = filled ? ICONS[name].replace('fill="none"', 'fill="#000"') : ICONS[name];
    src = "data:image/svg+xml;utf8," + encodeURIComponent(svg);
    iconSources.set(key, src);
  }
  return src;
};

/** A bundled icon drawn in the current text colour (`tint-current`). */
export function Icon(props: IconProps) {
  const size = () => props.size ?? 16;
  return (
    <Image
      src={iconSource(props.name, props.filled)}
      class={props.class ? `tint-current ${props.class}` : "tint-current"}
      style={{ width: size(), height: size() }}
      accessibilityLabel={props.label}
      accessibilityElementsHidden={!props.label}
      role={props.label ? "image" : undefined}
    />
  );
}

/** `onTile` is the one on Lumi's first tile (a public share), whose ink is dark in both appearances. */
export type ButtonVariant = "primary" | "secondary" | "ghost" | "danger" | "link" | "onTile";
export type ControlSize = "sm" | "md" | "lg";

const focusRing = "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";

const buttonVariant: Record<ButtonVariant, string> = {
  primary: "border border-transparent bg-primary hover:bg-primary-hover active:bg-primary-active",
  secondary: "border border-border-strong bg-transparent hover:bg-hover active:bg-active",
  ghost: "border border-transparent bg-transparent hover:bg-hover active:bg-active",
  danger: "border border-transparent bg-destructive hover:bg-destructive-hover active:bg-destructive-active",
  link: "border border-transparent bg-transparent hover:opacity-80 active:opacity-70",
  onTile: "border border-transparent bg-part-assets-fg hover:opacity-90 focus-visible:outline-part-assets-fg active:opacity-80",
};
const buttonText: Record<ButtonVariant, string> = {
  primary: "text-primary-foreground",
  secondary: "text-fg",
  ghost: "text-fg-muted group-hover:text-fg",
  danger: "text-destructive-foreground",
  link: "text-accent-text",
  onTile: "text-part-assets",
};
const buttonSize: Record<ControlSize, string> = {
  sm: "h-7 px-2.5",
  md: "h-8 px-3",
  lg: "h-10 px-4",
};
const linkSize: Record<ControlSize, string> = {
  sm: "h-7 px-0",
  md: "h-8 px-0",
  lg: "h-10 px-0",
};
const controlHeight: Record<ControlSize, string> = {
  sm: "h-7",
  md: "h-8",
  lg: "h-10",
};

export interface ButtonProps {
  /** The visible text, which is also the accessible name. */
  label: string;
  onPress: () => void;
  variant?: ButtonVariant;
  size?: ControlSize;
  disabled?: boolean;
  /** Waiting on its own action: shows a spinner and ignores repeat presses. */
  pending?: boolean;
  testID?: string;
  /** A decorative icon before the label (web/'s leadingIcon); tinted as the label. */
  leadingIcon?: IconName;
  /** A decorative icon after the label; tinted as the label. */
  trailingIcon?: IconName;
  /** A toggle button's state (`aria-pressed`); a pressed ghost button is filled. */
  pressed?: boolean;
  /** Stretch across the container's width. */
  fullWidth?: boolean;
  /** Expanded state for a disclosure or popup trigger. */
  expanded?: boolean | null;
  /** Whether the button opens a menu or popover. */
  hasPopup?: boolean;
}

export function Button(props: ButtonProps) {
  const variant = () => props.variant ?? "secondary";
  const size = () => props.size ?? "md";
  const textTone = () => (props.pressed && variant() === "ghost" ? "text-fg" : buttonText[variant()]);
  const press = () => {
    if (props.disabled || props.pending) return;
    props.onPress();
  };
  return (
    <BaseButton
      accessibilityLabel={props.label}
      accessibilityState={props.pressed !== undefined ? { pressed: props.pressed } : undefined}
      disabled={props.disabled}
      busy={props.pending}
      selected={props.pressed}
      expanded={props.expanded}
      hasPopup={props.hasPopup}
      testID={props.testID}
      onPress={press}
      class={`group flex-row items-center justify-center gap-1.5 rounded-md ${motion.press} ${variant() === "link" ? linkSize[size()] : buttonSize[size()]} ${buttonVariant[variant()]} aria-pressed:bg-bg-sunken ${props.fullWidth ? "w-full" : ""} ${focusRing} disabled:opacity-50`}
    >
      {/* The button itself is `busy`: its spinner is decorative, so the name is said (and found) once. */}
      <If when={props.pending}>
        <BusyMark />
      </If>
      <If when={!props.pending && props.leadingIcon}>
        <View class={textTone()}>
          <Icon name={props.leadingIcon!} size={16} />
        </View>
      </If>
      <Text class={`text-sm font-medium ${textTone()}`}>{props.label}</Text>
      <If when={props.trailingIcon}>
        <View class={textTone()}>
          <Icon name={props.trailingIcon!} size={16} />
        </View>
      </If>
    </BaseButton>
  );
}

export type IconButtonVariant = "ghost" | "outline" | "ink" | "danger" | "onLumi";

const iconButtonVariant: Record<IconButtonVariant, string> = {
  ghost: "border border-transparent bg-transparent text-fg-muted hover:bg-hover hover:text-fg active:bg-active",
  outline: "border border-border-strong bg-transparent text-fg hover:bg-hover active:bg-active",
  ink: "border border-transparent bg-primary text-primary-foreground hover:bg-primary-hover active:bg-primary-active",
  danger: "border border-transparent bg-transparent text-danger hover:bg-hover active:bg-active",
  /** On Lumi's own ground (the Agent panel's header), whose ink is dark in both appearances. */
  onLumi: "border border-transparent bg-transparent text-part-lumi-fg hover:bg-hover focus-visible:outline-part-lumi-fg active:bg-active",
};
const iconButtonSize: Record<ControlSize, string> = {
  sm: "size-7",
  md: "size-8",
  lg: "size-10",
};

export interface IconButtonProps {
  /** Required: an icon alone has no accessible name (contract 7). */
  label: string;
  icon: JSX.Element;
  onPress: () => void;
  variant?: IconButtonVariant;
  size?: ControlSize;
  disabled?: boolean;
  /** Waiting on its own action: shows a spinner and ignores repeat presses. */
  pending?: boolean;
  testID?: string;
  /** A toggle's state (`aria-pressed`). */
  pressed?: boolean;
  /** Drawn over a photograph or the dark media viewer. */
  onMedia?: boolean;
  /** Show the label as a tooltip on hover (default true). */
  tooltip?: boolean;
  /** Expanded state for a disclosure or popup trigger. */
  expanded?: boolean | null;
  /** Whether the button opens a menu or popover. */
  hasPopup?: boolean;
}

export function IconButton(props: IconButtonProps) {
  const variant = () => props.variant ?? "ghost";
  const size = () => props.size ?? "md";
  const toneClass = () => {
    if (props.onMedia) {
      return "border border-transparent bg-transparent text-on-media hover:bg-on-media-hover active:bg-on-media-hover aria-pressed:bg-on-media-hover";
    }
    // web/'s pressed toggle (a like, a shuffle) only takes the selected colour; no fill.
    return `${iconButtonVariant[variant()]} aria-pressed:text-accent-text`;
  };
  const press = () => {
    if (props.disabled || props.pending) return;
    props.onPress();
  };
  return (
    <BaseButton
      accessibilityLabel={props.label}
      accessibilityState={props.pressed !== undefined ? { pressed: props.pressed } : undefined}
      disabled={props.disabled}
      busy={props.pending}
      selected={props.pressed}
      expanded={props.expanded}
      hasPopup={props.hasPopup}
      testID={props.testID}
      onPress={press}
      tooltip={props.tooltip === false ? undefined : <Text>{props.label}</Text>}
      class={`items-center justify-center rounded-md ${motion.press} ${iconButtonSize[size()]} ${toneClass()} ${focusRing} disabled:opacity-50`}
    >
      <If when={props.pending} else={props.icon}>
        <BusyMark />
      </If>
    </BaseButton>
  );
}

/** Joins adjacent buttons into one horizontal group. */
export function ButtonGroup(props: { label?: string; children?: JSX.Element; testID?: string }) {
  return (
    <View role="group" accessibilityLabel={props.label} testID={props.testID} class="flex-row items-center gap-0.5 rounded-md border border-border bg-bg-sunken p-0.5">
      {props.children}
    </View>
  );
}

export interface PressableProps {
  /** Required: accessible name for the pressable surface. */
  label: string;
  onPress: () => void;
  disabled?: boolean;
  selected?: boolean;
  pressed?: boolean;
  expanded?: boolean | null;
  hasPopup?: boolean;
  testID?: string;
  class?: string;
  style?: StyleProp<ViewStyle>;
  children?: JSX.Element;
}

/** An unstyled `nsh/base` Button for custom clickable rows, tiles, and triggers. */
export function Pressable(props: PressableProps) {
  return (
    <BaseButton
      accessibilityLabel={props.label}
      accessibilityState={props.pressed !== undefined ? { pressed: props.pressed } : undefined}
      disabled={props.disabled}
      selected={props.selected}
      expanded={props.expanded}
      hasPopup={props.hasPopup}
      testID={props.testID}
      onPress={props.onPress}
      class={`${focusRing} disabled:opacity-50 ${props.class ?? ""}`}
      style={props.style}
    >
      {props.children}
    </BaseButton>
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
  /** Unified control height (`sm` 28, `md` 32, `lg` 40). */
  size?: ControlSize;
  /** Marks the field as required next to its label. */
  required?: boolean;
  /** Layout of the label and control (default `"vertical"`). */
  orientation?: "vertical" | "horizontal";
  /** Optional decorative icon inside the leading edge of the input. */
  leadingIcon?: IconName;
  /** Optional trailing slot inside the input box (for example a reveal button or unit). */
  trailing?: JSX.Element;
  /** Hides the visible label text while keeping `accessibilityLabel` on the input. */
  hideLabel?: boolean;
  /** Imperative ref to the inner `Input`. */
  inputRef?: (node: InputRef | null) => void;
}

export function Field(props: FieldProps) {
  const ime = compositionGuard();
  const errorLine = signal<ViewRef | null>(null);
  const size = () => props.size ?? "md";
  const horizontal = () => props.orientation === "horizontal";
  return (
    <View class={horizontal() ? "flex-row items-start gap-3" : "gap-1.5"}>
      {/* The input carries the name (contract 7); the visible label is hidden
          from assistive technology so the name is read once. nsh still names
          the Text with an aria-label, so E2E finds fields by role and name. */}
      <If when={!props.hideLabel}>
        <View class={horizontal() ? "w-32 pt-1.5 flex-row items-center gap-1" : "flex-row items-center gap-1"}>
          {/* web/'s Field label: body-strong in `fg` (`fg-faint` disabled); the required mark is a quiet asterisk. */}
          <Text accessibilityElementsHidden class={`text-sm font-medium ${props.disabled ? "text-fg-faint" : "text-fg"}`}>
            {props.label}
          </Text>
          <If when={props.required}>
            <Text accessibilityElementsHidden class="text-sm text-fg-subtle">
              *
            </Text>
          </If>
        </View>
      </If>
      <View class={horizontal() ? "min-w-0 flex-1 gap-1.5" : "gap-1.5"}>
        <View
          class={`flex-row items-center gap-2 rounded-md border bg-bg-raised px-2.5 ${motion.colors} ${controlHeight[size()]} ${props.error ? "border-danger" : "border-input focus-within:border-ring"} disabled:opacity-50`}
          disabled={props.disabled}
        >
          <If when={props.leadingIcon}>
            <View class="text-fg-subtle">
              <Icon name={props.leadingIcon!} size={14} />
            </View>
          </If>
          <View class="min-w-0 flex-1">
            <Input
              onCompositionChange={ime.onCompositionChange}
              onKeyDown={ime.onKeyDown}
              onKeyUp={ime.onKeyUp}
              ref={(node) => props.inputRef?.(node)}
              disabled={props.disabled}
              accessibilityLabel={props.label}
              accessibilityState={props.error ? { invalid: true } : undefined}
              accessibilityDescribedBy={props.error ? errorLine() : null}
              value={props.value}
              masked={props.masked}
              autoComplete={props.autoComplete}
              autoFocus={props.autoFocus}
              keyboardType={props.inputMode === "numeric" ? "number-pad" : undefined}
              maxLength={props.maxLength}
              placeholder={props.placeholder}
              testID={props.testID}
              class="text-sm text-fg placeholder:text-fg-faint"
              onChange={({ value }) => props.onChange(value)}
              onSubmit={() => {
                if (!ime.blocked()) props.onSubmit?.();
              }}
            />
          </View>
          {props.trailing}
        </View>
        {/* web/'s notes: the hint, then the error. */}
        <If when={props.hint}>
          <Text class="text-xs text-fg-muted">{props.hint}</Text>
        </If>
        <If when={props.error}>
          {/* web/'s error line: an alert icon, then the words, in `danger`. */}
          <View class="flex-row items-start gap-1 text-danger">
            <View class="pt-px">
              <Icon name="lucide/circle-alert" size={14} />
            </View>
            <Text ref={(node) => errorLine.set(node)} role="alert" class="min-w-0 flex-1 text-xs text-danger">
              {props.error}
            </Text>
          </View>
        </If>
      </View>
    </View>
  );
}

export interface PasswordInputProps extends Omit<FieldProps, "masked" | "trailing"> {
  /** Accessible name for the toggle while the password is hidden. */
  showPasswordLabel: string;
  /** Accessible name for the toggle while the password is visible. */
  hidePasswordLabel: string;
}

/** A password `Field` with a reveal toggle (web/'s PasswordInput). */
export function PasswordInput(props: PasswordInputProps) {
  const shown = signal(false);
  return (
    <Field
      label={props.label}
      value={props.value}
      onChange={props.onChange}
      onSubmit={props.onSubmit}
      error={props.error}
      masked={!shown()}
      autoComplete={props.autoComplete ?? "current-password"}
      autoFocus={props.autoFocus}
      maxLength={props.maxLength}
      placeholder={props.placeholder}
      testID={props.testID}
      hint={props.hint}
      disabled={props.disabled}
      size={props.size}
      required={props.required}
      orientation={props.orientation}
      hideLabel={props.hideLabel}
      leadingIcon={props.leadingIcon}
      inputRef={props.inputRef}
      trailing={
        <IconButton
          size="sm"
          tooltip={false}
          disabled={props.disabled}
          label={shown() ? props.hidePasswordLabel : props.showPasswordLabel}
          icon={<Icon name={shown() ? "lucide/eye-off" : "lucide/eye"} size={14} />}
          onPress={() => shown.update((v) => !v)}
        />
      }
    />
  );
}

export interface HeadingProps {
  level: 1 | 2 | 3;
  /** The words are a name (an album, a share), not the app's own: they keep the body face. */
  named?: boolean;
  children: string;
}

const headingClass = { 1: "text-xl", 2: "text-base", 3: "text-sm" };

export function Heading(props: HeadingProps) {
  return (
    <Text role="header" accessibilityLevel={props.level} class={`${headingClass[props.level]} ${headingFace(props.named)} text-fg`}>
      {props.children}
    </Text>
  );
}

/**
 * The few words lumilio-ui draws on its own (the package has no locales):
 * the app provides them from its catalog at the root.
 */
export interface UIStrings {
  /** A dialog's close button (web/'s top-right X). */
  close: string;
}

export const UIStringsContext = context<Accessor<UIStrings>>(() => ({ close: "Close" }));

export type LabelTone = "subtle" | "muted" | "faint" | "fg" | "warning" | "onMedia" | "ink";

const labelTone: Record<LabelTone, string> = {
  subtle: "text-fg-subtle",
  muted: "text-fg-muted",
  faint: "text-fg-faint",
  fg: "text-fg",
  warning: "text-warning",
  onMedia: "text-on-media-muted",
  ink: "text-ink-fg",
};

/**
 * The `label` type step as a style (DESIGN.md §4: 11 / 16, 0.06 em tracking;
 * none in Chinese, as web/'s `:lang(zh) .text-label`). nsh resolves
 * `text-<step>` only for Tailwind's own steps, so this and `LabelText` are
 * the one place that reads the `text-label` token (`gate.mjs lint`).
 */
export function labelStyle(): TextStyle {
  return {
    fontSize: token("text-label"),
    lineHeight: token("text-label--line-height"),
    letterSpacing: locale().toLowerCase().startsWith("zh") ? 0 : 0.66,
  };
}

export interface LabelTextProps {
  children: string;
  /** The text colour; `subtle` (`fg-subtle`) by default. */
  tone?: LabelTone;
  /** Layout only (padding, width, alignment, `truncate`), never a colour or a size. */
  class?: string;
  /** Widths and other layout; merged after the label type. */
  style?: TextStyle;
  role?: "header" | "columnheader";
  accessibilityLevel?: number;
  /** Tabular figures, for a count drawn in label type. */
  numeric?: boolean;
  testID?: string;
}

/**
 * An archive label (DESIGN.md §4 `label`: date headers, column heads, section
 * eyebrows): 11 px, medium weight, upper case. Every label in the app is drawn
 * by this, so section and table headers cannot drift in size, tracking or case.
 */
export function LabelText(props: LabelTextProps) {
  return (
    <Text
      role={props.role}
      accessibilityLevel={props.accessibilityLevel}
      testID={props.testID}
      class={`font-medium uppercase ${props.numeric ? "tabular-nums" : ""} ${labelTone[props.tone ?? "subtle"]} ${props.class ?? ""}`}
      style={{ ...labelStyle(), ...props.style }}
    >
      {props.children}
    </Text>
  );
}

export type LinkFeedback = "wash" | "opacity" | "none";

const linkFeedback: Record<LinkFeedback, string> = {
  // DESIGN.md Feedback: the background fades in under the pointer, darker while pressed.
  wash: `rounded-sm ${motion.colors} hover:bg-hover active:bg-active`,
  // Over media (tiles, thumbnails) the picture itself answers.
  opacity: `${motion.opacity} hover:opacity-90 active:opacity-80`,
  // The caller draws hover and pressed itself (navigation rows with a selected state).
  none: "",
};

export interface LinkProps {
  /** Required: the accessible name, usually the visible text. */
  label: string;
  /** Where the link goes (route path or external URL), shown in the hover hint. */
  href?: string;
  /** How `href` opens: `"app"` (default, leaves navigation to `onPress`/`onOpen`) or `"system"`. */
  openWith?: "app" | "system";
  onOpen?: (event: { href: string }) => void;
  onPress: () => void;
  /** A navigation entry: announced as the current page while it is one. */
  current?: boolean;
  /** How hover and press answer; `wash` by default. Focus is always the accent ring. */
  feedback?: LinkFeedback;
  /** Layout classes (and, with `feedback="none"`, the caller's own state classes). */
  class?: string;
  style?: StyleProp<ViewStyle>;
  testID?: string;
  children?: JSX.Element;
}

/**
 * Something that goes somewhere: `nsh/base` `Link` with web/'s hover, pressed
 * and focus-visible states. Features use this (or `TextLink`), never a bare
 * `<View role="link">` (`gate.mjs lint`), so no link can lose a state.
 */
export function Link(props: LinkProps) {
  return (
    <BaseLink
      href={props.href}
      openWith={props.openWith ?? "app"}
      onOpen={props.onOpen}
      accessibilityLabel={props.label}
      current={props.current}
      onPress={props.onPress}
      testID={props.testID}
      class={`${focusRing} ${linkFeedback[props.feedback ?? "wash"]} ${props.class ?? ""}`}
      style={props.style}
    >
      {props.children}
    </BaseLink>
  );
}

export type TextLinkTone = "accent" | "subtle" | "fg" | "onMedia";

const textLinkTone: Record<TextLinkTone, string> = {
  accent: "text-accent-text",
  subtle: "text-fg-subtle",
  fg: "text-fg",
  onMedia: "text-on-media",
};

/** A link drawn as words: `accent-text` by default (DESIGN.md: links take `accent-text`). */
export function TextLink(props: {
  label: string;
  href?: string;
  openWith?: "app" | "system";
  onPress: () => void;
  tone?: TextLinkTone;
  size?: "xs" | "sm";
  strong?: boolean;
  /** Layout classes of the link (`self-start`, `min-w-0`). */
  class?: string;
  testID?: string;
}) {
  return (
    <Link href={props.href} openWith={props.openWith} label={props.label} onPress={props.onPress} testID={props.testID} class={`min-w-0 ${props.class ?? ""}`}>
      <Text class={`truncate ${props.size === "xs" ? "text-xs" : "text-sm"} ${props.strong ? "font-medium" : ""} ${textLinkTone[props.tone ?? "accent"]}`}>{props.label}</Text>
    </Link>
  );
}

// Controls, overlays and the toaster ship as lumilio-ui/controls, /overlays
// and /toast: their shared nsh/base part (540 KB of runtime wasm) would link
// into every chunk that imports this index, used or not (Phase 1).

// ---------------------------------------------------------------------------
// Plain views: no nsh/base parts, so free to import anywhere.

export type BadgeTone = "neutral" | "accent" | "success" | "warning" | "danger";
export type BadgeVariant = "outline" | "plain";

// web/'s outlined Badge (DESIGN.md "a neutral outlined badge"): no fill, the
// tone's border (the strong hairline, or the tone's colour at 30%).
const badgeBox: Record<BadgeTone, string> = {
  neutral: "border-border-strong",
  accent: "border-accent-text/30",
  success: "border-success/30",
  warning: "border-warning/30",
  danger: "border-danger/30",
};
const badgeText: Record<BadgeTone, string> = {
  neutral: "text-fg-muted",
  accent: "text-accent-text",
  success: "text-success",
  warning: "text-warning",
  danger: "text-danger",
};

export function Badge(props: { children: string; tone?: BadgeTone; variant?: BadgeVariant; icon?: IconName }) {
  const tone = () => props.tone ?? "neutral";
  const plain = () => props.variant === "plain";
  return (
    <View class={`flex-row items-center gap-1 self-start rounded-sm px-1.5 py-0.5 ${plain() ? "bg-bg-sunken" : `border ${badgeBox[tone()]}`}`}>
      <If when={props.icon}>
        <View class={badgeText[tone()]}>
          <Icon name={props.icon!} size={12} />
        </View>
      </If>
      <Text class={`text-xs font-medium ${badgeText[tone()]}`}>{props.children}</Text>
    </View>
  );
}

/** A keyboard shortcut cap (web/'s Kbd). */
export function Kbd(props: { children: string }) {
  return (
    <View class="self-center rounded-sm border border-border bg-bg-sunken px-1.5 py-0.5">
      <Text class="font-mono text-xs text-fg-subtle">{props.children}</Text>
    </View>
  );
}

/** A formatted numeric count with tabular figures (web/'s Count). */
export function Count(props: { value: number; format?: (value: number) => string; zeroMuted?: boolean; class?: string }) {
  const text = () => (props.format ? props.format(props.value) : props.value.toLocaleString());
  return <Text class={`tabular-nums text-sm ${props.zeroMuted && props.value === 0 ? "text-fg-faint" : "text-fg"} ${props.class ?? ""}`}>{text()}</Text>;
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
  disabled?: boolean;
  testID?: string;
}

export function ListItem(props: ListItemProps) {
  const body = () => (
    <>
      {props.leading}
      <View class="min-w-0 flex-1 gap-0.5">
        <Text class="text-sm text-fg">{props.title}</Text>
        <If when={props.description}>
          <Text class="text-xs text-fg-muted">{props.description}</Text>
        </If>
      </View>
      {props.trailing}
    </>
  );
  return (
    <If
      when={props.onPress}
      else={
        <View testID={props.testID} class={`flex-row items-center gap-3 rounded-md px-3 py-2 ${props.selected ? "bg-hover" : ""}`}>
          {body()}
        </View>
      }
    >
      <BaseButton
        accessibilityLabel={props.title}
        selected={props.selected}
        disabled={props.disabled}
        onPress={props.onPress}
        testID={props.testID}
        class={`flex-row items-center gap-3 rounded-md px-3 py-2 ${motion.colors} hover:bg-hover active:bg-active selected:bg-hover ${focusRing} disabled:opacity-50`}
      >
        {body()}
      </BaseButton>
    </If>
  );
}

/** The empty state every list and page needs: what is missing and what to do. */
export function Empty(props: { title: string; description?: string; action?: JSX.Element; icon?: IconName }) {
  return (
    <View class="items-center gap-2 p-8">
      <If when={props.icon}>
        <View class="text-fg-faint">
          <Icon name={props.icon!} size={32} />
        </View>
      </If>
      <Text class="text-base font-semibold text-fg">{props.title}</Text>
      <If when={props.description}>
        <Text class="text-sm text-fg-muted">{props.description}</Text>
      </If>
      {props.action}
    </View>
  );
}

/** A loading placeholder of a given size. */
export function Skeleton(props: { width?: number | `${number}%`; height?: number; round?: boolean }) {
  return (
    <View
      accessibilityElementsHidden
      class={`bg-bg-sunken ${props.round ? "rounded-full" : "rounded-md"}`}
      // web/'s Skeleton fills its column unless given a width.
      style={{ width: props.width ?? "100%", height: props.height ?? 12 }}
    />
  );
}

/** An indeterminate busy mark with a name for screen readers. */
/**
 * A control's own waiting mark (a pending button, an inline edit saving): the
 * control is `busy` and named, so the mark is decorative and its name is said,
 * and found by tests, once.
 */
function BusyMark() {
  return <View accessibilityElementsHidden class="animate-spin rounded-full border-2 border-border border-t-accent" style={{ width: 14, height: 14 }} />;
}

export function Spinner(props: { label: string; size?: number; /** Over a photo or the media black: the on-media roles. */ onMedia?: boolean }) {
  const size = () => props.size ?? 16;
  return (
    <View
      role="progressbar"
      accessibilityLabel={props.label}
      accessibilityState={{ busy: true }}
      class={`animate-spin rounded-full border-2 ${props.onMedia ? "border-on-media-border border-t-on-media" : "border-border border-t-accent"}`}
      style={{ width: size(), height: size() }}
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
export function Alert(props: { tone?: AlertTone; title?: string; children?: JSX.Element | string | null; action?: JSX.Element; onDismiss?: () => void; dismissLabel?: string; testID?: string }) {
  const tone = () => props.tone ?? "neutral";
  return (
    <View
      testID={props.testID}
      role={tone() === "danger" || tone() === "warning" ? "alert" : "status"}
      accessibilityLiveRegion={tone() === "danger" || tone() === "warning" ? undefined : "polite"}
      class="flex-row items-start gap-3 rounded-lg border border-border bg-bg-sunken p-3"
    >
      <View class={`mt-0.5 ${alertIcon[tone()].class}`}>
        <Icon name={alertIcon[tone()].name} />
      </View>
      <View class="min-w-0 flex-1 gap-0.5">
        <If when={props.title}>
          <Text class="text-sm font-medium text-fg">{props.title}</Text>
        </If>
        {typeof props.children === "string" ? <Text class="text-sm text-fg">{props.children}</Text> : (props.children ?? null)}
      </View>
      {props.action ?? null}
      <If when={props.onDismiss && props.dismissLabel}>
        <IconButton size="sm" label={props.dismissLabel!} icon={<Icon name="lucide/x" size={14} />} onPress={() => props.onDismiss?.()} />
      </If>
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
  return (
    <If when={props.chips.length > 0}>
      <View class="flex-row flex-wrap items-center gap-1.5">
        <Each of={props.chips} key={(chip) => chip.key}>
          {(chip) => (
            <View class="h-7 flex-row items-center gap-1 rounded-md border border-border-strong bg-bg-raised pl-2 pr-1">
              <Text class="text-xs text-fg">{chip().label}</Text>
              <IconButton size="sm" label={chip().removeLabel} icon={<Icon name="lucide/x" size={12} />} onPress={() => chip().onRemove()} />
            </View>
          )}
        </Each>
        <If when={Boolean(props.onClearAll && props.clearAllLabel && props.chips.length > 1)}>
          <Button variant="ghost" size="sm" label={props.clearAllLabel!} onPress={() => props.onClearAll?.()} />
        </If>
      </View>
    </If>
  );
}

/**
 * A search box named by `label` (web/'s top-bar island field): the name is
 * its placeholder too; Enter submits.
 */
export function SearchField(props: {
  label: string;
  placeholder?: string;
  value: string;
  onChange: (value: string) => void;
  onSubmit: (value: string) => void;
  disabled?: boolean;
  size?: ControlSize;
  trailing?: JSX.Element;
  testID?: string;
  inputRef?: (node: InputRef | null) => void;
}) {
  const ime = compositionGuard();
  const size = () => props.size ?? "md";
  return (
    <View
      disabled={props.disabled}
      class={`flex-row items-center gap-2 rounded-md border border-input bg-bg-raised px-2.5 ${motion.colors} focus-within:border-ring disabled:opacity-50 ${controlHeight[size()]}`}
    >
      <View class="text-fg-subtle">
        <Icon name="lucide/search" size={14} />
      </View>
      <View class="min-w-0 flex-1">
        <Input
          onCompositionChange={ime.onCompositionChange}
          onKeyDown={ime.onKeyDown}
          onKeyUp={ime.onKeyUp}
          disabled={props.disabled}
          accessibilityLabel={props.label}
          placeholder={props.placeholder ?? props.label}
          value={props.value}
          testID={props.testID}
          returnKeyType="search"
          ref={(node) => props.inputRef?.(node)}
          class="text-sm text-fg placeholder:text-fg-faint"
          onChange={({ value }) => props.onChange(value)}
          onSubmit={() => {
            if (!ime.blocked()) props.onSubmit(props.value);
          }}
        />
      </View>
      {props.trailing}
    </View>
  );
}

/**
 * Replaces a page's header row while items are selected (web/'s
 * SelectionBar): clear, the count, then the bulk actions.
 */
export function SelectionBar(props: { label: string; countLabel: string; clearLabel: string; onClose: () => void; actions?: JSX.Element | null }) {
  return (
    <View role="toolbar" accessibilityLabel={props.label} class="min-h-8 flex-row flex-wrap items-center gap-2">
      <IconButton size="sm" label={props.clearLabel} icon={<Icon name="lucide/x" />} onPress={props.onClose} />
      <Text accessibilityLiveRegion="polite" class="text-sm font-medium text-fg">
        {props.countLabel}
      </Text>
      <If when={props.actions}>
        <View class="ml-auto flex-row flex-wrap items-center gap-1.5">{props.actions}</View>
      </If>
    </View>
  );
}

/**
 * Several lines edited where they are shown (web/'s Textarea): named by
 * `label`, saved by `onCommit` when the focus leaves it and the text changed.
 */
export function TextArea(props: {
  label: string;
  value: string;
  onCommit: (value: string) => void;
  placeholder?: string;
  maxLength?: number;
  disabled?: boolean;
  invalid?: boolean;
  error?: string;
  rows?: number;
}) {
  const draft = signal<string | null>(null);
  const errorLine = signal<ViewRef | null>(null);
  const isInvalid = () => Boolean(props.invalid || props.error);
  return (
    <View class="gap-1.5">
      <View
        class={`rounded-md border bg-bg-raised px-2.5 py-1.5 ${motion.colors} ${isInvalid() ? "border-danger" : "border-input focus-within:border-ring"} disabled:opacity-50`}
        disabled={props.disabled}
      >
        <Input
          multiline
          disabled={props.disabled}
          accessibilityLabel={props.label}
          accessibilityState={isInvalid() ? { invalid: true } : undefined}
          accessibilityDescribedBy={props.error ? errorLine() : null}
          placeholder={props.placeholder}
          maxLength={props.maxLength}
          value={draft() ?? props.value}
          class="text-sm text-fg placeholder:text-fg-faint"
          style={{ minHeight: (props.rows ?? 3) * 20 }}
          onChange={({ value }) => draft.set(value)}
          onBlur={() => {
            const next = draft();
            draft.set(null);
            if (next !== null && next !== props.value) props.onCommit(next);
          }}
        />
      </View>
      <If when={props.error}>
        <Text ref={(node) => errorLine.set(node)} role="alert" class="text-xs text-danger">
          {props.error}
        </Text>
      </If>
    </View>
  );
}

export interface InlineEditProps {
  /** Accessible name describing what is edited. */
  label: string;
  value: string;
  /** Persist the new value. Rejecting keeps edit mode open and displays the error. */
  onCommit: (next: string) => void | Promise<void>;
  placeholder?: string;
  /** Return an error message to reject the value, or null to accept. */
  validate?: (next: string) => string | null;
  disabled?: boolean;
  testID?: string;
}

/** Edit one short value in place (web/'s InlineEdit). */
export function InlineEdit(props: InlineEditProps) {
  const ime = compositionGuard();
  const editing = signal(false);
  const draft = signal("");
  const pending = signal(false);
  const error = signal<string | null>(null);
  const errorLine = signal<ViewRef | null>(null);
  let input: InputRef | null = null;
  let settled = false;

  const begin = () => {
    if (props.disabled) return;
    settled = false;
    draft.set(props.value);
    error.set(null);
    editing.set(true);
    queueMicrotask(() => input?.focus());
  };

  const cancel = () => {
    settled = true;
    error.set(null);
    editing.set(false);
  };

  const commit = async () => {
    if (pending() || settled) return;
    const next = draft();
    if (next === props.value) {
      cancel();
      return;
    }
    const problem = props.validate?.(next) ?? null;
    if (problem) {
      error.set(problem);
      return;
    }
    pending.set(true);
    error.set(null);
    try {
      await props.onCommit(next);
      settled = true;
      editing.set(false);
    } catch (failure) {
      error.set(failure instanceof Error ? failure.message : String(failure));
    } finally {
      pending.set(false);
    }
  };

  return (
    <If
      when={editing()}
      else={
        <BaseButton
          accessibilityLabel={props.label}
          disabled={props.disabled}
          testID={props.testID}
          onPress={begin}
          class={`h-8 flex-row items-center rounded-md border border-transparent px-2 ${motion.colors} hover:bg-hover active:bg-active ${focusRing} disabled:opacity-50`}
        >
          <Text class={`min-w-0 flex-1 truncate text-sm ${props.value ? "text-fg" : "text-fg-faint"}`}>{props.value || props.placeholder || ""}</Text>
        </BaseButton>
      }
    >
      <View class="gap-1">
        <View class={`h-8 flex-row items-center gap-2 rounded-md border bg-bg-raised px-2 ${error() ? "border-danger" : "border-border-strong focus-within:border-ring"}`}>
          <View class="min-w-0 flex-1">
            <Input
              onCompositionChange={ime.onCompositionChange}
              onKeyDown={ime.onKeyDown}
              onKeyUp={ime.onKeyUp}
              ref={(node) => {
                input = node;
              }}
              value={draft()}
              disabled={pending()}
              placeholder={props.placeholder}
              accessibilityLabel={props.label}
              accessibilityState={error() ? { invalid: true } : undefined}
              accessibilityDescribedBy={error() ? errorLine() : null}
              class="text-sm text-fg placeholder:text-fg-faint"
              onChange={({ value }) => {
                draft.set(value);
                if (error()) error.set(null);
              }}
              onKeyPress={({ key }) => {
                if (ime.blocked()) return;
                if (key === "Escape") cancel();
              }}
              onSubmit={() => {
                if (!ime.blocked()) void commit();
              }}
              onBlur={() => {
                if (!ime.blocked()) void commit();
              }}
            />
          </View>
          <If when={pending()}>
            <BusyMark />
          </If>
        </View>
        <If when={error()}>
          <Text ref={(node) => errorLine.set(node)} role="alert" class="text-xs text-danger">
            {error()}
          </Text>
        </If>
      </View>
    </If>
  );
}
