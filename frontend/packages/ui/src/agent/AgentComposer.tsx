// The panel's composer: the island's prompt grown into a field that wraps
// (mirrors web/src/ui/agent/AgentComposer.tsx). Mode, mentions, and context
// sit above the text as removable chips; `/` and `@` open the shared picker
// above the field; Send turns into Stop while the agent works, and the rim
// carries the same light as the island's.
import { compositionGuard } from "../composition";
import { Button as BaseButton, Input } from "nsh/base";
import { computed, effect, keymap, signal, Text, View, type InputRef } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { Icon, Kbd, Spinner } from "../index";
import { AgentPicker } from "./AgentPicker";
import { FoldChips, type FoldChipItem } from "./FoldChips";
import type { AgentContextItem, AgentModeOption, IslandMention } from "./model";
import { RimLight, type RimMode } from "./RimLight";
import { useAgentStrings } from "./strings";

const RADIUS = 10;
const focusRing = "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";

type Trigger = { kind: "mode" | "mention"; start: number; query: string };

/** The `/` or `@` token at the end of the text, with no whitespace in it. */
function activeTrigger(text: string): Trigger | null {
  const match = /(?:^|\s)([/@])([^\s]*)$/.exec(text);
  if (!match) return null;
  const leadingSpace = match[0].startsWith(" ") ? 1 : 0;
  return {
    kind: match[1] === "/" ? "mode" : "mention",
    start: match.index + leadingSpace,
    query: match[2].toLowerCase(),
  };
}

function stripTrigger(text: string, trigger: Trigger): string {
  return text.slice(0, trigger.start);
}

export type AgentComposerState = "idle" | "running" | "approval";

export interface AgentComposerProps {
  modes: AgentModeOption[];
  mode: string | null;
  onModeChange: (mode: string | null) => void;
  mentionOptions: IslandMention[];
  mentions: IslandMention[];
  onMentionsChange: (mentions: IslandMention[]) => void;
  context?: AgentContextItem[];
  onRemoveContext?: (id: string) => void;
  /** `running` draws the comet on the rim; `approval` breathes amber. Both offer Stop. */
  state: AgentComposerState;
  stopping?: boolean;
  disabled?: boolean;
  placeholder?: string;
  /** One line under the field: a partial failure of the mention sources. */
  notice?: JSX.Element;
  onSubmit: (text: string) => void;
  onStop: () => void;
  /** Called when the `@` picker opens so callers can lazy-load candidates. */
  onOpenMentions?: () => void;
}

export function AgentComposer(props: AgentComposerProps) {
  const ime = compositionGuard();
  const strings = useAgentStrings();
  const value = signal("");
  const pick = signal(0);
  let inputRef: InputRef | null = null;

  const trigger = computed(() => activeTrigger(value()));
  const busy = computed(() => props.state !== "idle");
  const canSend = computed(() => !props.disabled && !busy() && !trigger() && value().trim().length > 0);
  const glow = computed<RimMode>(() =>
    props.state === "running" ? "run" : props.state === "approval" ? "wait" : "off",
  );

  const filteredModes = computed(() => {
    const active = trigger();
    if (!active || active.kind !== "mode") return [];
    return props.modes.filter(
      (item) =>
        !active.query ||
        item.label.toLowerCase().includes(active.query) ||
        item.id.toLowerCase().includes(active.query),
    );
  });

  const filteredMentions = computed(() => {
    const active = trigger();
    if (!active || active.kind !== "mention") return [];
    return props.mentionOptions
      .filter(
        (item) =>
          !active.query ||
          item.label.toLowerCase().includes(active.query) ||
          (item.kindLabel ?? item.kind).toLowerCase().includes(active.query),
      )
      .slice(0, 40);
  });

  const count = computed(() => {
    const active = trigger();
    if (!active) return 0;
    return active.kind === "mode" ? filteredModes().length : filteredMentions().length;
  });

  const pickIndex = computed(() => (count() > 0 ? Math.min(pick(), count() - 1) : 0));

  // An input keeps its caret keys, and `onKeyPress` reports only typed text,
  // Backspace and Return: while a picker is open its keys are bound here
  // (the newest binding wins over the panel's Escape), and unbound as it closes.
  const pickerOpen = computed(() => Boolean(trigger()));
  effect(() => {
    if (!pickerOpen()) return;
    return keymap.bind(
      {
        escape: () => {
          const active = trigger();
          if (active && !ime.blocked()) value.set(stripTrigger(value(), active));
        },
        up: () => {
          if (count() > 0 && !ime.blocked()) pick.set((pickIndex() - 1 + count()) % count());
        },
        down: () => {
          if (count() > 0 && !ime.blocked()) pick.set((pickIndex() + 1) % count());
        },
        tab: () => {
          if (count() > 0 && !ime.blocked()) choose(pickIndex());
        },
      },
      { when: "always", overFocused: true },
    );
  });

  const choose = (index: number) => {
    const active = trigger();
    if (!active) return;
    if (active.kind === "mode") {
      const item = filteredModes()[index];
      if (!item) return;
      props.onModeChange(item.id);
    } else {
      const item = filteredMentions()[index];
      if (!item) return;
      const exists = props.mentions.some((m) => m.id === item.id);
      props.onMentionsChange(
        exists ? props.mentions.filter((m) => m.id !== item.id) : [...props.mentions, item],
      );
    }
    value.set(stripTrigger(value(), active));
    pick.set(0);
    queueMicrotask(() => inputRef?.focus());
  };

  const openTrigger = (char: "/" | "@") => {
    if (props.disabled) return;
    if (char === "@") props.onOpenMentions?.();
    const cur = value();
    const needsSpace = cur.length > 0 && !/\s$/.test(cur);
    value.set(`${cur}${needsSpace ? " " : ""}${char}`);
    pick.set(0);
    queueMicrotask(() => inputRef?.focus());
  };

  const submit = () => {
    const text = value().replace(/\s+/g, " ").trim();
    if (!text || !canSend()) return;
    props.onSubmit(text);
    value.set("");
    pick.set(0);
  };

  const modeOption = computed(() => props.modes.find((item) => item.id === props.mode));

  const chips = computed<FoldChipItem[]>(() => [
    ...(props.mode
      ? [
          {
            key: `mode:${props.mode}`,
            label: `/${modeOption()?.label ?? props.mode}`,
            strong: true,
            removeLabel: strings().removeChip(modeOption()?.label ?? props.mode),
            onRemove: () => props.onModeChange(null),
          },
        ]
      : []),
    ...props.mentions.map((item) => ({
      key: `mention:${item.id}`,
      label: `@${item.label}`,
      removeLabel: strings().removeChip(item.label),
      onRemove: () => props.onMentionsChange(props.mentions.filter((m) => m.id !== item.id)),
    })),
    ...(props.context ?? []).map((item) => ({
      key: `context:${item.id}`,
      label: item.label,
      removeLabel: strings().removeChip(item.label),
      onRemove: () => props.onRemoveContext?.(item.id),
    })),
  ]);

  const placeholderText = computed(
    () =>
      props.placeholder ??
      (modeOption() ? strings().composerMode(modeOption()!.label) : strings().prompt),
  );

  return (
    <View class="relative gap-2">
      <If when={trigger()}>
        {(active) => (
          <View class="overflow-hidden rounded-lg border border-border bg-bg-raised shadow-md">
            <AgentPicker
              maxHeight={240}
              label={active().kind === "mode" ? strings().pickMode : strings().pickMention}
              empty={active().kind === "mode" ? strings().noModes : strings().noMentions}
              activeIndex={pickIndex()}
              onHover={(index) => pick.set(index)}
              onPick={choose}
              items={
                active().kind === "mode"
                  ? filteredModes().map((item) => ({
                      id: item.id,
                      title: `/${item.label}`,
                      subtitle: item.description,
                      selected: props.mode === item.id,
                      trailing:
                        props.mode === item.id ? (
                          <View class="text-accent-text">
                            <Icon name="lucide/check" size={14} />
                          </View>
                        ) : undefined,
                    }))
                  : filteredMentions().map((item) => {
                      const activeMention = props.mentions.some((m) => m.id === item.id);
                      return {
                        id: item.id,
                        title: item.label,
                        selected: activeMention,
                        trailing: (
                          <View class="shrink-0 flex-row items-center gap-1.5">
                            <Text class="text-xs text-fg-subtle">
                              {item.kindLabel ?? item.kind}
                            </Text>
                            <If when={activeMention}>
                              <View class="text-accent-text">
                                <Icon name="lucide/check" size={12} />
                              </View>
                            </If>
                          </View>
                        ),
                      };
                    })
              }
              footer={
                <View class="shrink-0 flex-row items-center gap-3 border-t border-border bg-bg-sunken px-3 py-1.5">
                  <View class="flex-row items-center gap-1">
                    <Kbd>↑</Kbd>
                    <Kbd>↓</Kbd>
                    <Text class="text-xs text-fg-subtle">{strings().navigate}</Text>
                  </View>
                  <View class="flex-row items-center gap-1">
                    <Kbd>↵</Kbd>
                    <Text class="text-xs text-fg-subtle">{strings().select}</Text>
                  </View>
                  <View class="ml-auto">
                    <Kbd>esc</Kbd>
                  </View>
                </View>
              }
            />
          </View>
        )}
      </If>

      <View class="relative" style={{ borderRadius: RADIUS }}>
        <RimLight mode={glow()} radius={RADIUS} />
        <View
          class={`gap-1.5 rounded-lg border bg-bg-raised p-2 transition-colors duration-300 ${
            glow() !== "off" ? "border-transparent" : "border-border-strong"
          }`}
          style={{ borderRadius: RADIUS }}
        >
          <If when={chips().length > 0}>
            <View class="flex-row flex-wrap items-center gap-1.5 px-1 pt-0.5">
              <FoldChips items={chips()} />
            </View>
          </If>

          <View class="px-1.5 py-1">
            <Input
              onCompositionChange={ime.onCompositionChange}
              onKeyDown={ime.onKeyDown}
              onKeyUp={ime.onKeyUp}
              ref={(node) => {
                inputRef = node;
              }}
              multiline
              disabled={props.disabled}
              accessibilityLabel={strings().composer}
              placeholder={placeholderText()}
              value={value()}
              class="text-sm text-fg placeholder:text-fg-faint"
              style={{ minHeight: 32, maxHeight: 140 }}
              onChange={({ value: next }) => {
                value.set(next);
                pick.set(0);
                if (activeTrigger(next)?.kind === "mention") props.onOpenMentions?.();
              }}
              onKeyPress={({ key }) => {
                if (ime.blocked()) return;
                const active = trigger();
                if (active) {
                  if (key === "Escape") {
                    value.set(stripTrigger(value(), active));
                    return;
                  }
                  if (count() > 0 && (key === "ArrowDown" || key === "ArrowUp")) {
                    const step = key === "ArrowDown" ? 1 : -1;
                    pick.set((pickIndex() + step + count()) % count());
                    return;
                  }
                  if (key === "Enter" || key === "Tab") {
                    if (count() > 0) choose(pickIndex());
                    return;
                  }
                }
                if (key === "Backspace" && !value()) {
                  if (props.mentions.length > 0) {
                    props.onMentionsChange(props.mentions.slice(0, -1));
                  } else if (props.mode) {
                    props.onModeChange(null);
                  }
                  return;
                }
                if (key === "Enter") {
                  submit();
                }
              }}
            />
          </View>

          <View class="flex-row items-center gap-1">
            <BaseButton
              accessibilityLabel={strings().pickMode}
              accessibilityState={{ pressed: Boolean(props.mode) }}
              selected={Boolean(props.mode)}
              disabled={props.disabled}
              tooltip={<Text>{strings().pickMode}</Text>}
              onPress={() => openTrigger("/")}
              class={`size-7 items-center justify-center rounded-full transition-colors duration-150 disabled:opacity-50 ${
                props.mode
                  ? "bg-accent-soft text-accent-text"
                  : "text-fg-muted hover:bg-hover hover:text-fg active:bg-active"
              } ${focusRing}`}
            >
              <View class={props.mode ? "text-accent-text" : "text-fg-muted"}>
                <Icon name="lucide/slash" size={14} />
              </View>
            </BaseButton>

            <BaseButton
              accessibilityLabel={strings().pickMention}
              disabled={props.disabled}
              tooltip={<Text>{strings().pickMention}</Text>}
              onPress={() => openTrigger("@")}
              class={`size-7 items-center justify-center rounded-full text-fg-muted transition-colors duration-150 hover:bg-hover hover:text-fg active:bg-active disabled:opacity-50 ${focusRing}`}
            >
              <View class="text-fg-muted">
                <Icon name="lucide/at-sign" size={14} />
              </View>
            </BaseButton>

            <View class="ml-auto">
              <If
                when={busy()}
                else={
                  <BaseButton
                    accessibilityLabel={strings().send}
                    disabled={!canSend()}
                    onPress={submit}
                    class={`size-7 items-center justify-center rounded-full border transition-colors duration-150 ${
                      canSend()
                        ? "border-primary bg-primary hover:bg-primary-hover active:bg-primary-active"
                        : "border-border bg-bg-sunken"
                    } ${focusRing}`}
                  >
                    <View class={canSend() ? "text-primary-foreground" : "text-fg-faint"}>
                      <Icon name="lucide/arrow-up" size={14} />
                    </View>
                  </BaseButton>
                }
              >
                <BaseButton
                  accessibilityLabel={strings().stop}
                  busy={props.stopping}
                  disabled={props.stopping}
                  onPress={props.onStop}
                  class={`size-7 items-center justify-center rounded-full border border-border-strong bg-bg transition-colors duration-150 hover:bg-hover active:bg-active disabled:opacity-50 ${focusRing}`}
                >
                  <If
                    when={props.stopping}
                    else={
                      <View class="text-fg">
                        <View accessibilityElementsHidden class="bg-fg" style={{ width: 10, height: 10, borderRadius: 2 }} />
                      </View>
                    }
                  >
                    <Spinner size={12} label={strings().working} />
                  </If>
                </BaseButton>
              </If>
            </View>
          </View>
        </View>
      </View>
      {props.notice ?? null}
    </View>
  );
}
