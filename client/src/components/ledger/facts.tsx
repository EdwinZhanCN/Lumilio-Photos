// Ledger fact primitives (mirrors web/src/components/ledger/facts.tsx):
// SpecStrip, DefinitionList, CapacityBar, and StatusSentence.
import { Text, View } from "nsh";
import { LabelText } from "lumilio-ui";
import type { JSX } from "nsh/jsx-runtime";
import { Progress } from "lumilio-ui/controls";

export interface SpecStripItem {
  label: string;
  /** `null` or `undefined` draws a dash, so every measurement keeps its slot. */
  value: JSX.Element | string | number | null | undefined;
}

export interface SpecStripProps {
  items: SpecStripItem[];
  /** Drawn in a `black` Workbench panel. */
  onMedia?: boolean;
  /** The list's accessible name. */
  label?: string;
}

/**
 * Several measurements of one object: equal slots on one line (web/'s
 * `minmax(0, 120px)` grid), a list of label-and-value items.
 */
export function SpecStrip(props: SpecStripProps) {
  const onMedia = () => Boolean(props.onMedia);
  return (
    // One row of equal slots up to 120 px each, which give way in a narrow
    // panel. A label longer than its slot wraps rather than losing its end,
    // and the values stay on one line at the foot of the row.
    <View
      web={{ element: "ul" }}
      accessibilityLabel={props.label}
      style={{ display: "grid", gridTemplateColumns: `repeat(${props.items.length}, minmax(0, 120px))`, columnGap: 16 }}
    >
      <Each of={props.items} key={(item) => item.label}>
        {(item) => (
          <View web={{ element: "li" }} class="min-w-0 justify-between gap-0.5">
            <LabelText tone={onMedia() ? "onMedia" : "subtle"}>{item().label}</LabelText>
            <If
              when={item().value !== null && item().value !== undefined}
              else={
                <Text class={`tabular-nums text-sm font-medium ${onMedia() ? "text-on-media-muted" : "text-fg-faint"}`}>
                  —
                </Text>
              }
            >
              {typeof item().value === "string" || typeof item().value === "number" ? (
                <Text
                  class={`truncate tabular-nums text-sm font-medium ${onMedia() ? "text-on-media" : "text-fg"}`}
                >
                  {String(item().value)}
                </Text>
              ) : (
                (item().value as JSX.Element)
              )}
            </If>
          </View>
        )}
      </Each>
    </View>
  );
}

export interface DefinitionListItem {
  label: string;
  value: JSX.Element | string | number | null | undefined;
}

export interface DefinitionListProps {
  items: DefinitionListItem[];
  /** Width of the label column in px. Default 96. */
  labelWidth?: number;
  onMedia?: boolean;
  /** The list's accessible name. */
  label?: string;
}

/**
 * Properties and their values: a label column in `fg-subtle`, a value column.
 * nsh has no term and definition roles, so it is a list whose items each hold
 * one property and its value.
 */
export function DefinitionList(props: DefinitionListProps) {
  const labelWidth = () => props.labelWidth ?? 96;
  const onMedia = () => Boolean(props.onMedia);
  return (
    <View web={{ element: "ul" }} accessibilityLabel={props.label} class="gap-1.5">
      <Each of={props.items} key={(item) => item.label}>
        {(item) => (
          <View web={{ element: "li" }} class="flex-row items-baseline gap-3">
            <Text
              class={`shrink-0 text-sm ${onMedia() ? "text-on-media-muted" : "text-fg-subtle"}`}
              style={{ width: labelWidth() }}
            >
              {item().label}
            </Text>
            <View class="min-w-0 flex-1">
              <If
                when={item().value !== null && item().value !== undefined}
                else={
                  <Text class={`text-sm ${onMedia() ? "text-on-media-muted" : "text-fg-faint"}`}>
                    —
                  </Text>
                }
              >
                {typeof item().value === "string" || typeof item().value === "number" ? (
                  <Text class={`text-sm ${onMedia() ? "text-on-media" : "text-fg"}`}>
                    {String(item().value)}
                  </Text>
                ) : (
                  (item().value as JSX.Element)
                )}
              </If>
            </View>
          </View>
        )}
      </Each>
    </View>
  );
}

export interface CapacityBarProps {
  used: number;
  total: number;
  label: string;
}

/** A quantity drawn as a straight bar, in one neutral colour. */
export function CapacityBar(props: CapacityBarProps) {
  const ratio = () => (props.total > 0 ? Math.min(1, Math.max(0, props.used / props.total)) : 0);
  // It sits in a Group's sunken lead: the track keeps a visible colour there.
  return <Progress label={props.label} value={ratio()} tone="neutral" onSunken />;
}

export interface StatusSentenceProps {
  /** `ok` nothing needs the person; `busy` work is in progress; `attention` something needs them. */
  tone: "ok" | "busy" | "attention";
  /** A real sentence, with a verb and a full stop. */
  children: string | JSX.Element;
  /** When the facts were last checked. */
  caption?: string;
}

const dotClass: Record<StatusSentenceProps["tone"], string> = {
  ok: "bg-fg-faint",
  busy: "bg-accent",
  attention: "bg-warning",
};

/** The first thing on a status page: one sentence that answers "does anything need me?". */
export function StatusSentence(props: StatusSentenceProps) {
  return (
    <View role="status" accessibilityLiveRegion="polite" class="gap-0.5">
      <View class="flex-row items-center gap-2">
        <View accessibilityElementsHidden class={`size-2 shrink-0 rounded-full ${dotClass[props.tone]}`} />
        <View class="min-w-0 flex-1">
          {typeof props.children === "string" ? (
            <Text class="text-sm text-fg-muted">{props.children}</Text>
          ) : (
            props.children
          )}
        </View>
      </View>
      <If when={Boolean(props.caption)}>
        <Text class="pl-4 text-xs text-fg-subtle">{props.caption!}</Text>
      </If>
    </View>
  );
}
