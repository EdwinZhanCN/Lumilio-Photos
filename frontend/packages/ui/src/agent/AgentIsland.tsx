// The Search / Agent Island (mirrors web/src/ui/agent/AgentIsland.tsx).
//
// One continuous surface with two physical forms, `pill` (36 px) and `expand`
// (256 px), animated with a native spring on height and corner radius. A
// running agent draws a comet around the rim; a pending approval breathes amber.
import { compositionGuard } from "../composition";
import { Button as BaseButton, Input } from "nsh/base";
import {
  computed,
  untracked,
  type ViewRef,
  effect,
  keymap,
  reduceMotion,
  Scroll,
  signal,
  Text,
  View,
  type InputRef,
} from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { Button, Icon, LabelText } from "../index";
import { AgentPicker } from "./AgentPicker";
import { FoldChips, type FoldChipItem } from "./FoldChips";
import {
  traceIcon,
  type AgentContextItem,
  type AgentModeOption,
  type IslandMention,
  type IslandPhase,
  type IslandTraceBlock,
  type TraceView,
} from "./model";
import { RimLight, type RimMode } from "./RimLight";
import { useAgentStrings } from "./strings";
import { TraceStage } from "./TraceStage";

const H_PILL = 36;
const H_EXPANDED = 256;
const R_PILL = H_PILL / 2;
const R_EXPANDED = 10;
/** Chips shown beside the prompt before the rest fold into a count. */
const VISIBLE_SCOPE = 2;
const focusRing = "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";

type TriggerKind = "mode" | "mention" | null;
type BodyKey = "none" | "mode" | "mention" | "approval" | "trace";
type MiddleKey = "search" | "prompt" | "running" | "approval" | "done";
type RightKey = "none" | "hint" | "clear" | "stop" | "chevron" | "send";

function activeTrigger(text: string): { kind: TriggerKind; query: string } {
  const match = /(?:^|\s)([/@])([^\s]*)$/.exec(text);
  if (!match) return { kind: null, query: "" };
  return {
    kind: match[1] === "/" ? "mode" : "mention",
    query: match[2].toLowerCase(),
  };
}

function stripTrigger(text: string): string {
  return text.replace(/(?:^|\s)[/@][^\s]*$/, (full) => (full.startsWith(" ") ? " " : ""));
}

/** What a send carries: the text, the one-turn mode, and the typed mentions. */
export interface AgentIslandSubmit {
  prompt: string;
  mode: string | null;
  mentions: IslandMention[];
}

export interface AgentIslandHandle {
  /** Focuses the search field, or the prompt while the agent is on. */
  focus: () => void;
}

export interface AgentIslandProps {
  islandRef?: (handle: AgentIslandHandle | null) => void;
  phase: IslandPhase;
  /** Whether the container is in its fixed-height `expand` form. */
  expanded?: boolean;
  /** Initial trace body mode inside `expand`. */
  initialTraceView?: TraceView;
  /** Initial prompt text (useful for gallery specimens like `/` or `@`). */
  initialPrompt?: string;
  /** Initial active mode chip. */
  initialMode?: string | null;
  /** Initial active mention chips. */
  initialMentions?: IslandMention[];
  /** The `/` menu. */
  modes?: AgentModeOption[];
  /** The `@` menu's candidates; the island filters them as the person types. */
  mentionOptions?: IslandMention[];
  /** Context the next turn carries; each one can be dropped for that turn. */
  context?: AgentContextItem[];
  onRemoveContext?: (id: string) => void;
  /** Without the agent the island is only a search field. */
  agentAvailable?: boolean;
  /** Search field value; uncontrolled when `onSearchChange` is absent. */
  searchQuery?: string;
  /** Overrides the search field's placeholder and name (Music searches tracks). */
  searchLabel?: string;
  /** Shown at the right of an empty search field (the shortcut that focuses it). */
  searchHint?: JSX.Element;
  /** Running step label. */
  runningStep?: IslandTraceBlock | null;
  stepProgress?: { current: number; total: number } | null;
  /** Trace history blocks for Done / Running / Approval. */
  blocks?: IslandTraceBlock[];
  /** Selected trace id. */
  selectedTraceId?: string | null;
  /** Render in flow (for static specimens and header bars) instead of floating. */
  inline?: boolean;
  /** Draws a step's body; plain text when absent. */
  renderBody?: (block: IslandTraceBlock) => JSX.Element;
  onPhaseChange?: (next: IslandPhase) => void;
  onExpandedChange?: (open: boolean) => void;
  onSearchChange?: (value: string) => void;
  onSubmitSearch?: (value: string) => void;
  onSubmitPrompt?: (payload: AgentIslandSubmit) => void;
  onStop?: () => void;
  onSelectTrace?: (id: string) => void;
  onApprove?: (blockId: string, approved: boolean) => void;
  /** Offers to continue in the full agent surface from the trace. */
  onOpenFull?: () => void;
  /** Called when the `@` picker opens so callers can lazy-load candidates. */
  onOpenMentions?: () => void;
}

export function AgentIsland(props: AgentIslandProps) {
  const ime = compositionGuard();
  const strings = useAgentStrings();
  const localSearch = signal(props.searchQuery ?? "");
  const prompt = signal(props.initialPrompt ?? "");
  const mode = signal<string | null>(props.initialMode ?? null);
  const mentions = signal<IslandMention[]>(props.initialMentions ?? []);
  const traceView = signal<TraceView>(props.initialTraceView ?? "detail");
  const localSelectedId = signal<string | null>(props.selectedTraceId ?? null);
  const pick = signal(0);

  let searchInput: InputRef | null = null;
  let promptInput: InputRef | null = null;

  props.islandRef?.({
    focus: () => {
      if (props.phase === "search") searchInput?.focus();
      else promptInput?.focus();
    },
  });

  const currentSearch = computed(() =>
    props.onSearchChange ? (props.searchQuery ?? "") : localSearch(),
  );
  const setSearch = (next: string) => {
    if (props.onSearchChange) props.onSearchChange(next);
    else localSearch.set(next);
  };

  const blocks = computed(() => props.blocks ?? []);
  const modes = computed(() => props.modes ?? []);
  const mentionOptions = computed(() => props.mentionOptions ?? []);
  const contextItems = computed(() => props.context ?? []);
  const agentAvailable = computed(() => props.agentAvailable !== false);
  const expanded = computed(() => Boolean(props.expanded));
  const isAgentActive = computed(() => props.phase !== "search");

  const activeTraceId = computed(
    () => props.selectedTraceId ?? localSelectedId() ?? blocks()[blocks().length - 1]?.id ?? null,
  );
  const selectTrace = (id: string) => {
    localSelectedId.set(id);
    props.onSelectTrace?.(id);
  };

  const canTypePrompt = computed(
    () => props.phase === "agent" || (props.phase === "done" && expanded()),
  );
  const trigger = computed(() =>
    canTypePrompt() ? activeTrigger(prompt()) : { kind: null as TriggerKind, query: "" },
  );

  const isExpanded = computed(
    () =>
      props.phase === "approval" ||
      Boolean(trigger().kind) ||
      (expanded() && (props.phase === "done" || props.phase === "running")),
  );

  const filteredModes = computed(() => {
    const query = trigger().query;
    return modes().filter(
      (item) =>
        !query ||
        item.label.toLowerCase().includes(query) ||
        item.id.toLowerCase().includes(query),
    );
  });

  const filteredMentions = computed(() => {
    const query = trigger().query;
    return mentionOptions()
      .filter(
        (item) =>
          !query ||
          item.label.toLowerCase().includes(query) ||
          (item.kindLabel ?? item.kind).toLowerCase().includes(query),
      )
      .slice(0, 40);
  });

  const pickerCount = computed(() => {
    const kind = trigger().kind;
    if (kind === "mode") return filteredModes().length;
    if (kind === "mention") return filteredMentions().length;
    return 0;
  });
  const pickIndex = computed(() => (pickerCount() > 0 ? Math.min(pick(), pickerCount() - 1) : 0));

  const selectedTrace = computed(
    () => blocks().find((b) => b.id === activeTraceId()) ?? blocks()[blocks().length - 1] ?? null,
  );
  const approvalBlock = computed(
    () =>
      blocks().find((b) => b.kind === "approval" && b.status === "pending") ??
      (selectedTrace()?.kind === "approval" ? selectedTrace() : null),
  );

  // Spring-driven shell height & corner radius (pill 36px <-> expanded 256px).
  let shell: ViewRef | undefined;
  let previous = untracked(isExpanded);
  effect(() => {
    const open = isExpanded();
    if (open !== previous && !reduceMotion()) {
      shell?.animateLayout({
        type: "spring",
        stiffness: open ? 280 : 360,
        damping: open ? 24 : 32,
      });
    }
    previous = open;
  });

  const glowMode = computed<RimMode>(() =>
    props.phase === "running" ? "run" : props.phase === "approval" ? "wait" : "off",
  );

  // Actions
  const handleToggle = () => {
    if (props.phase === "search") {
      props.onPhaseChange?.("agent");
      props.onExpandedChange?.(false);
      queueMicrotask(() => promptInput?.focus());
    } else {
      props.onPhaseChange?.("search");
      props.onExpandedChange?.(false);
      prompt.set("");
      queueMicrotask(() => searchInput?.focus());
    }
  };

  const handleSubmit = () => {
    if (props.phase === "search") {
      props.onSubmitSearch?.(currentSearch());
      return;
    }
    if (!canTypePrompt()) return;
    if (trigger().kind) return;
    const clean = prompt().trim();
    if (!clean) return;
    props.onSubmitPrompt?.({ prompt: clean, mode: mode(), mentions: mentions() });
    prompt.set("");
    mode.set(null);
    mentions.set([]);
  };

  const toggleMention = (item: IslandMention) => {
    const cur = mentions();
    mentions.set(
      cur.some((m) => m.id === item.id) ? cur.filter((m) => m.id !== item.id) : [...cur, item],
    );
  };

  const pickMode = (index: number) => {
    const item = filteredModes()[index];
    if (!item) return;
    mode.set(item.id);
    prompt.set(stripTrigger(prompt()));
    pick.set(0);
    queueMicrotask(() => promptInput?.focus());
  };

  const pickMention = (index: number) => {
    const item = filteredMentions()[index];
    if (!item) return;
    toggleMention(item);
    prompt.set(stripTrigger(prompt()));
    pick.set(0);
    queueMicrotask(() => promptInput?.focus());
  };

  // An input keeps its caret keys, and `onKeyPress` reports only typed text,
  // Backspace and Return: while the `/` or `@` picker is open its keys are
  // bound here (newest wins over the island's own Escape) and unbound as it closes.
  const pickerOpen = computed(() => Boolean(trigger().kind));
  effect(() => {
    if (!pickerOpen()) return;
    const choose = () => (trigger().kind === "mode" ? pickMode(pickIndex()) : pickMention(pickIndex()));
    return keymap.bind(
      {
        escape: () => {
          if (!ime.blocked()) prompt.set(stripTrigger(prompt()));
        },
        up: () => {
          const count = pickerCount();
          if (count > 0 && !ime.blocked()) pick.set((pickIndex() - 1 + count) % count);
        },
        down: () => {
          const count = pickerCount();
          if (count > 0 && !ime.blocked()) pick.set((pickIndex() + 1) % count);
        },
        tab: () => {
          if (pickerCount() > 0 && !ime.blocked()) choose();
        },
      },
      { when: "always", overFocused: true },
    );
  });

  const openTrace = () => {
    traceView.set("detail");
    props.onExpandedChange?.(true);
  };

  // Slot discriminators
  const leftKey = computed<"status" | "toggle" | "glyph">(() =>
    props.phase === "running" || props.phase === "approval"
      ? "status"
      : agentAvailable()
        ? "toggle"
        : "glyph",
  );
  const statusBlock = computed(() =>
    props.phase === "approval" ? approvalBlock() : (props.runningStep ?? null),
  );

  const middleKey = computed<MiddleKey>(() =>
    props.phase === "search"
      ? "search"
      : props.phase === "running"
        ? "running"
        : props.phase === "approval"
          ? "approval"
          : props.phase === "done" && !expanded()
            ? "done"
            : "prompt",
  );

  const rightKey = computed<RightKey>(() =>
    props.phase === "search"
      ? currentSearch()
        ? "clear"
        : props.searchHint
          ? "hint"
          : "none"
      : props.phase === "running" || props.phase === "approval"
        ? "stop"
        : props.phase === "done" && (!expanded() || !prompt().trim())
          ? "chevron"
          : "send",
  );

  const bodyKey = computed<BodyKey>(() =>
    !isExpanded()
      ? "none"
      : trigger().kind === "mode"
        ? "mode"
        : trigger().kind === "mention"
          ? "mention"
          : props.phase === "approval" && approvalBlock()?.approval
            ? "approval"
            : blocks().length > 0
              ? "trace"
              : "none",
  );

  const scopeChips = computed<FoldChipItem[]>(() => [
    ...mentions().map((item) => ({
      key: `mention:${item.id}`,
      label: `@${item.label}`,
      removeLabel: strings().removeChip(item.label),
      onRemove: () => toggleMention(item),
    })),
    ...contextItems().map((item) => ({
      key: `context:${item.id}`,
      label: item.label,
      removeLabel: strings().removeChip(item.label),
      onRemove: () => props.onRemoveContext?.(item.id),
    })),
  ]);

  const chipItems = computed<FoldChipItem[]>(() => {
    const activeMode = mode();
    const modeLabel = modes().find((m) => m.id === activeMode)?.label ?? activeMode;
    return [
      ...(activeMode
        ? [
            {
              key: `mode:${activeMode}`,
              label: `/${modeLabel}`,
              strong: true,
              removeLabel: strings().removeChip(modeLabel ?? activeMode),
              onRemove: () => mode.set(null),
            },
          ]
        : []),
      ...scopeChips().slice(0, VISIBLE_SCOPE),
    ];
  });

  const overflow = computed(() => Math.max(0, scopeChips().length - VISIBLE_SCOPE));
  const searchName = computed(() => props.searchLabel ?? strings().search);
  const promptReady = computed(() => Boolean(prompt().trim()) && !trigger().kind);

  const surfaceTone = computed(() => {
    if (glowMode() !== "off") return "border-transparent bg-bg-raised";
    if (isExpanded()) return "border-border-strong bg-bg-raised";
    if (props.phase === "running") return "border-border-strong bg-bg-sunken";
    if (isAgentActive()) return "border-accent bg-bg";
    return "border-border-strong bg-bg";
  });

  return (
    <View class="relative w-full" ref={(node) => { shell = node; }} style={{ height: isExpanded() ? H_EXPANDED : H_PILL }}>
      <RimLight mode={glowMode()} radius={isExpanded() ? R_EXPANDED : R_PILL} />
      <View
        class={`flex-1 overflow-hidden border ${surfaceTone()} ${isExpanded() ? "shadow-md" : ""}`}
        style={{
          borderRadius: isExpanded() ? R_EXPANDED : R_PILL,
          transitionProperty: reduceMotion() ? "none" : "border-radius, background-color, border-color",
          transitionTimingFunction: isExpanded() ? "spring(280, 24)" : "spring(360, 32)",
        }}
      >
        {/* Top 34 px pill bar */}
        <View
          role={props.phase === "search" ? "search" : undefined}
          class="h-[34px] shrink-0 flex-row items-center gap-2 px-1"
        >
          {/* Left slot */}
          <If when={leftKey() === "status"}>
            <View class="size-7 shrink-0 items-center justify-center rounded-full border border-border bg-bg">
              {traceIcon(statusBlock(), true, strings().working)}
            </View>
          </If>
          <If when={leftKey() === "glyph"}>
            <View accessibilityElementsHidden class="size-7 shrink-0 items-center justify-center text-fg-subtle">
              <Icon name="lucide/search" size={14} />
            </View>
          </If>
          <If when={leftKey() === "toggle"}>
            <BaseButton
              accessibilityLabel={isAgentActive() ? strings().deactivate : strings().activate}
              accessibilityState={{ pressed: isAgentActive() }}
              selected={isAgentActive()}
              tooltip={<Text>{isAgentActive() ? strings().deactivate : strings().activate}</Text>}
              onPress={handleToggle}
              class={`size-7 shrink-0 items-center justify-center rounded-full border transition-colors duration-150 ${
                isAgentActive()
                  ? "border-accent bg-accent-soft text-accent-text"
                  : "border-border bg-bg-sunken text-fg-muted hover:border-border-strong hover:bg-hover hover:text-fg active:bg-active"
              } ${focusRing}`}
            >
              <View class={isAgentActive() ? "text-accent-text" : "text-fg-muted"}>
                <Icon name="ai" size={16} />
              </View>
            </BaseButton>
          </If>

          {/* Middle slot */}
          <View class="min-w-0 flex-1">
            <If when={middleKey() === "search"}>
              <Input
                onCompositionChange={ime.onCompositionChange}
                onKeyDown={ime.onKeyDown}
                onKeyUp={ime.onKeyUp}
                ref={(node) => {
                  searchInput = node;
                }}
                value={currentSearch()}
                accessibilityLabel={searchName()}
                placeholder={searchName()}
                returnKeyType="search"
                class="text-sm text-fg placeholder:text-fg-faint"
                onChange={({ value }) => setSearch(value)}
                onSubmit={() => { if (!ime.blocked()) handleSubmit(); }}
              />
            </If>

            <If when={middleKey() === "running"}>
              <BaseButton
                accessibilityLabel={
                  props.runningStep?.meta ?? props.runningStep?.label ?? strings().working
                }
                expanded={expanded()}
                onPress={() => props.onExpandedChange?.(!expanded())}
                class={`min-w-0 flex-1 flex-row items-center gap-2 ${focusRing}`}
              >
                <Text class="min-w-0 flex-1 truncate text-sm font-medium text-fg">
                  {props.runningStep?.meta ?? props.runningStep?.label ?? strings().working}
                </Text>
                <If when={Boolean(props.stepProgress)}>
                  <Text class="shrink-0 tabular-nums text-xs text-fg-subtle">
                    {`${props.stepProgress!.current} / ${props.stepProgress!.total}`}
                  </Text>
                </If>
              </BaseButton>
            </If>

            <If when={middleKey() === "approval"}>
              <Text class="truncate text-sm font-medium text-fg">
                {strings().approvalRequired}
              </Text>
            </If>

            <If when={middleKey() === "done"}>
              <BaseButton
                accessibilityLabel={selectedTrace()?.meta ? `${strings().done} ${selectedTrace()!.meta}` : strings().done}
                onPress={openTrace}
                class={`min-w-0 flex-1 flex-row items-center gap-2 ${focusRing}`}
              >
                <Text class="shrink-0 text-sm font-medium text-fg">{strings().done}</Text>
                <If when={Boolean(selectedTrace()?.meta)}>
                  <Text class="min-w-0 flex-1 truncate text-xs text-fg-subtle">
                    {selectedTrace()!.meta!}
                  </Text>
                </If>
              </BaseButton>
            </If>

            <If when={middleKey() === "prompt"}>
              <View class="min-w-0 flex-1 flex-row items-center gap-1.5 overflow-hidden">
                <FoldChips items={chipItems()} />
                <If when={overflow() > 0}>
                  <Text class="shrink-0 tabular-nums text-xs text-fg-subtle">
                    {`+${overflow()}`}
                  </Text>
                </If>
                <View class="min-w-0 flex-1">
                  <Input
                    onCompositionChange={ime.onCompositionChange}
                    onKeyDown={ime.onKeyDown}
                    onKeyUp={ime.onKeyUp}
                    ref={(node) => {
                      promptInput = node;
                    }}
                    value={prompt()}
                    accessibilityLabel={
                      props.phase === "done" ? strings().followUp : strings().prompt
                    }
                    placeholder={props.phase === "done" ? strings().followUp : strings().prompt}
                    class="text-sm text-fg placeholder:text-fg-faint"
                    onChange={({ value }) => {
                      prompt.set(value);
                      pick.set(0);
                      if (activeTrigger(value).kind === "mention") props.onOpenMentions?.();
                    }}
                    onKeyPress={({ key }) => {
                      if (ime.blocked()) return;
                      const active = trigger();
                      if (active.kind) {
                        const count = pickerCount();
                        if (key === "Escape") {
                          prompt.set(stripTrigger(prompt()));
                          return;
                        }
                        if (count > 0 && (key === "ArrowDown" || key === "ArrowUp")) {
                          const step = key === "ArrowDown" ? 1 : -1;
                          pick.set((pickIndex() + step + count) % count);
                          return;
                        }
                        if (count > 0 && (key === "Enter" || key === "Tab")) {
                          if (active.kind === "mode") pickMode(pickIndex());
                          else pickMention(pickIndex());
                          return;
                        }
                      }
                      if (key === "Backspace" && !prompt()) {
                        if (mentions().length > 0) mentions.set(mentions().slice(0, -1));
                        else if (mode()) mode.set(null);
                      }
                    }}
                    onSubmit={() => {
                      if (ime.blocked()) return;
                      const active = trigger();
                      if (active.kind) {
                        if (pickerCount() > 0) {
                          if (active.kind === "mode") pickMode(pickIndex());
                          else pickMention(pickIndex());
                        }
                        return;
                      }
                      handleSubmit();
                    }}
                  />
                </View>
              </View>
            </If>
          </View>

          {/* Right slot */}
          <If when={rightKey() === "hint"}>
            <View class="shrink-0 flex-row items-center pr-1.5">{props.searchHint}</View>
          </If>

          <If when={rightKey() === "clear"}>
            <BaseButton
              accessibilityLabel={strings().clearSearch}
              onPress={() => {
                setSearch("");
                queueMicrotask(() => searchInput?.focus());
              }}
              class={`size-7 shrink-0 items-center justify-center rounded-full text-fg-muted transition-colors duration-150 hover:bg-hover hover:text-fg active:bg-active ${focusRing}`}
            >
              <View class="text-fg-muted">
                <Icon name="lucide/x" size={14} />
              </View>
            </BaseButton>
          </If>

          <If when={rightKey() === "stop"}>
            <BaseButton
              accessibilityLabel={strings().stop}
              onPress={() => props.onStop?.()}
              class={`size-7 shrink-0 items-center justify-center rounded-full border border-border-strong bg-bg transition-colors duration-150 hover:bg-hover active:bg-active ${focusRing}`}
            >
              <View class="text-fg">
                <View accessibilityElementsHidden class="bg-fg" style={{ width: 10, height: 10, borderRadius: 2 }} />
              </View>
            </BaseButton>
          </If>

          <If when={rightKey() === "chevron"}>
            <BaseButton
              accessibilityLabel={expanded() ? strings().collapse : strings().expand}
              expanded={expanded()}
              onPress={() => (expanded() ? props.onExpandedChange?.(false) : openTrace())}
              class={`size-7 shrink-0 items-center justify-center rounded-full border border-border-strong bg-bg-sunken transition-colors duration-150 hover:bg-hover active:bg-active ${focusRing}`}
            >
              <View
                class="text-fg-muted"
                style={{ transform: [{ rotate: expanded() ? "180deg" : "0deg" }] }}
              >
                <Icon name="lucide/chevron-down" size={14} />
              </View>
            </BaseButton>
          </If>

          <If when={rightKey() === "send"}>
            <BaseButton
              accessibilityLabel={strings().send}
              disabled={!promptReady()}
              onPress={handleSubmit}
              class={`size-7 shrink-0 items-center justify-center rounded-full border transition-colors duration-150 ${
                promptReady()
                  ? "border-primary bg-primary hover:bg-primary-hover active:bg-primary-active"
                  : "border-border bg-bg-sunken"
              } ${focusRing}`}
            >
              <View class={promptReady() ? "text-primary-foreground" : "text-fg-faint"}>
                <Icon name="lucide/arrow-up" size={14} />
              </View>
            </BaseButton>
          </If>
        </View>

        {/* Hairline + expanded body */}
        <If when={bodyKey() !== "none"}>
          <View
            accessibilityElementsHidden
            class="h-px shrink-0 bg-border"
            style={{ opacity: isExpanded() ? 1 : 0 }}
          />
          <View class="min-h-0 flex-1">
            <If when={bodyKey() === "mode"}>
              <AgentPicker
                label={strings().modes}
                empty={strings().noModes}
                activeIndex={pickIndex()}
                onHover={(index) => pick.set(index)}
                onPick={pickMode}
                items={filteredModes().map((item) => ({
                  id: item.id,
                  title: `/${item.label}`,
                  subtitle: item.description,
                  selected: mode() === item.id,
                  trailing:
                    mode() === item.id ? (
                      <View class="text-accent-text">
                        <Icon name="lucide/check" size={14} />
                      </View>
                    ) : undefined,
                }))}
              />
            </If>

            <If when={bodyKey() === "mention"}>
              <AgentPicker
                label={strings().mentions}
                empty={strings().noMentions}
                activeIndex={pickIndex()}
                onHover={(index) => pick.set(index)}
                onPick={pickMention}
                items={filteredMentions().map((item) => {
                  const active = mentions().some((m) => m.id === item.id);
                  return {
                    id: item.id,
                    title: item.label,
                    selected: active,
                    trailing: (
                      <View class="shrink-0 flex-row items-center gap-1.5">
                        <Text class="text-xs text-fg-subtle">{item.kindLabel ?? item.kind}</Text>
                        <If when={active}>
                          <View class="text-accent-text">
                            <Icon name="lucide/check" size={12} />
                          </View>
                        </If>
                      </View>
                    ),
                  };
                })}
              />
            </If>

            <If when={bodyKey() === "approval" ? approvalBlock() : null}>
              {(block) => <ApprovalView block={block()} onApprove={props.onApprove} />}
            </If>

            <If when={bodyKey() === "trace"}>
              <TraceStage
                blocks={blocks()}
                selectedId={selectedTrace()?.id ?? null}
                view={traceView()}
                onSelect={selectTrace}
                onViewChange={(view) => traceView.set(view)}
                renderBody={props.renderBody}
                onOpenFull={props.onOpenFull}
              />
            </If>
          </View>
        </If>
      </View>
    </View>
  );
}

function ApprovalView(props: {
  block: IslandTraceBlock;
  onApprove?: (blockId: string, approved: boolean) => void;
}) {
  const strings = useAgentStrings();
  return (
    <If when={props.block.approval}>
      {(approval) => (
        <View class="min-h-0 flex-1 justify-between p-4">
          <Scroll class="min-h-0 flex-1">
            <View class="gap-1.5">
              <LabelText tone="warning">{strings().approvalRequired}</LabelText>
              <Text class="text-base font-semibold text-fg">{approval().title}</Text>
              <If when={Boolean(approval().detail)}>
                <Text class="text-sm text-fg-muted">{approval().detail}</Text>
              </If>
            </View>
          </Scroll>
          <View class="flex-row items-center justify-end gap-2 pt-2">
            <Button
              size="sm"
              variant="secondary"
              label={strings().cancel}
              onPress={() => props.onApprove?.(props.block.id, false)}
            />
            <Button
              size="sm"
              variant="primary"
              label={approval().confirmLabel || strings().approve}
              onPress={() => props.onApprove?.(props.block.id, true)}
            />
          </View>
        </View>
      )}
    </If>
  );
}
