import {
  useCallback,
  useId,
  useLayoutEffect,
  useRef,
  useState,
  type CSSProperties,
  type KeyboardEvent,
  type ReactNode,
} from "react";
import { ArrowUp, AtSign, Check, Slash, Square } from "lucide-react";
import { Spinner } from "../button";
import { cx } from "../cx";
import { Kbd } from "../display";
import { Swap, bake, springs } from "../spring";
import { AgentPicker } from "./AgentPicker";
import { FoldChips, type FoldChipItem } from "./FoldChips";
import type { AgentContextItem, AgentModeOption, IslandMention } from "./model";
import { RimLight, useBoxRim } from "./RimLight";
import { useAgentStrings } from "./strings";

const MAX_HEIGHT = 140;
const RADIUS = 10;

type Trigger = { kind: "mode" | "mention"; start: number; query: string };

/** The `/` or `@` token right before the caret, with no whitespace in it. */
function triggerAt(text: string, caret: number): Trigger | null {
  for (let i = caret - 1; i >= 0; i--) {
    const ch = text[i];
    if (ch === "@" || ch === "/") {
      if (i > 0 && !/\s/.test(text[i - 1])) return null;
      const query = text.slice(i + 1, caret);
      return { kind: ch === "/" ? "mode" : "mention", start: i, query: query.toLowerCase() };
    }
    if (/\s/.test(ch)) return null;
  }
  return null;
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
  notice?: ReactNode;
  onSubmit: (text: string) => void;
  onStop: () => void;
  className?: string;
}

/**
 * The panel's composer: the island's prompt grown into a field that wraps.
 * Mode, mentions, and context sit above the text as chips that fold in and
 * out; `/` and `@` open the shared picker above the field, which keeps the
 * focus; Send turns into Stop while the assistant works, and the field's rim
 * carries the same light as the island's.
 */
export function AgentComposer({
  modes,
  mode,
  onModeChange,
  mentionOptions,
  mentions,
  onMentionsChange,
  context = [],
  onRemoveContext,
  state,
  stopping = false,
  disabled = false,
  placeholder,
  notice,
  onSubmit,
  onStop,
  className,
}: AgentComposerProps) {
  const strings = useAgentStrings();
  const pickerId = useId();
  const boxRef = useRef<HTMLDivElement>(null);
  const glowRef = useRef<HTMLDivElement>(null);
  const textRef = useRef<HTMLTextAreaElement>(null);
  const pendingCaret = useRef<number | null>(null);
  const rim = useBoxRim(boxRef, RADIUS);

  const [value, setValue] = useState("");
  const [trigger, setTrigger] = useState<Trigger | null>(null);
  const [pick, setPick] = useState(0);

  useLayoutEffect(() => {
    const el = textRef.current;
    if (!el) return;
    if (pendingCaret.current !== null) {
      const pos = pendingCaret.current;
      pendingCaret.current = null;
      el.focus();
      el.setSelectionRange(pos, pos);
    }
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight, MAX_HEIGHT)}px`;
  }, [value]);

  const sync = useCallback(() => {
    const el = textRef.current;
    if (!el) return;
    const next = triggerAt(el.value, el.selectionStart ?? el.value.length);
    setTrigger((prev) =>
      prev?.kind === next?.kind && prev?.start === next?.start && prev?.query === next?.query
        ? prev
        : next,
    );
    setPick(0);
  }, []);

  const busy = state !== "idle";
  const canSend = !disabled && !busy && value.trim().length > 0;

  const filteredModes =
    trigger?.kind === "mode"
      ? modes.filter(
          (m) =>
            !trigger.query ||
            m.label.toLowerCase().includes(trigger.query) ||
            m.id.toLowerCase().includes(trigger.query),
        )
      : [];
  const filteredMentions =
    trigger?.kind === "mention"
      ? mentionOptions
          .filter(
            (m) =>
              !trigger.query ||
              m.label.toLowerCase().includes(trigger.query) ||
              (m.kindLabel ?? m.kind).toLowerCase().includes(trigger.query),
          )
          .slice(0, 40)
      : [];
  const count = trigger?.kind === "mode" ? filteredModes.length : filteredMentions.length;
  const pickIndex = count ? Math.min(pick, count - 1) : 0;

  /** Removes the trigger token being typed and puts the caret where it was. */
  const stripTrigger = (t: Trigger) => {
    const caret = textRef.current?.selectionStart ?? value.length;
    const end = Math.max(caret, t.start + 1);
    setValue(value.slice(0, t.start) + value.slice(end));
    pendingCaret.current = t.start;
    setTrigger(null);
  };

  const choose = (index: number) => {
    if (!trigger) return;
    if (trigger.kind === "mode") {
      const item = filteredModes[index];
      if (!item) return;
      onModeChange(item.id);
    } else {
      const item = filteredMentions[index];
      if (!item) return;
      onMentionsChange(
        mentions.some((m) => m.id === item.id)
          ? mentions.filter((m) => m.id !== item.id)
          : [...mentions, item],
      );
    }
    stripTrigger(trigger);
  };

  /** The toolbar buttons type the trigger, so they share the typing flow. */
  const openTrigger = (char: "/" | "@") => {
    if (disabled) return;
    const el = textRef.current;
    const caret = el?.selectionStart ?? value.length;
    const needsSpace = caret > 0 && !/\s/.test(value[caret - 1] ?? "");
    const insert = `${needsSpace ? " " : ""}${char}`;
    const start = caret + insert.length - 1;
    setValue(value.slice(0, caret) + insert + value.slice(caret));
    pendingCaret.current = start + 1;
    setTrigger({ kind: char === "/" ? "mode" : "mention", start, query: "" });
    setPick(0);
  };

  const submit = () => {
    const text = value.replace(/\s+/g, " ").trim();
    if (!text || !canSend) return;
    onSubmit(text);
    setValue("");
    setTrigger(null);
  };

  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.nativeEvent.isComposing) return;
    if (trigger) {
      if (event.key === "Escape") {
        event.preventDefault();
        stripTrigger(trigger);
        return;
      }
      if (count > 0 && (event.key === "ArrowDown" || event.key === "ArrowUp")) {
        event.preventDefault();
        const step = event.key === "ArrowDown" ? 1 : -1;
        setPick((pickIndex + step + count) % count);
        return;
      }
      if (event.key === "Enter" || event.key === "Tab") {
        event.preventDefault();
        if (count > 0) choose(pickIndex);
        return;
      }
    }
    if (event.key === "Backspace" && !value) {
      if (mentions.length > 0) onMentionsChange(mentions.slice(0, -1));
      else if (mode) onModeChange(null);
      return;
    }
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault();
      submit();
    }
  };

  const modeOption = modes.find((m) => m.id === mode);
  const chips: FoldChipItem[] = [
    ...(mode
      ? [
          {
            key: `mode:${mode}`,
            label: `/${modeOption?.label ?? mode}`,
            strong: true,
            removeLabel: strings.removeChip(modeOption?.label ?? mode),
            onRemove: () => onModeChange(null),
          },
        ]
      : []),
    ...mentions.map((item) => ({
      key: `mention:${item.id}`,
      label: `@${item.label}`,
      removeLabel: strings.removeChip(item.label),
      onRemove: () => onMentionsChange(mentions.filter((m) => m.id !== item.id)),
    })),
    ...context.map((item) => ({
      key: `context:${item.id}`,
      label: item.label,
      removeLabel: strings.removeChip(item.label),
      onRemove: () => onRemoveContext?.(item.id),
    })),
  ];

  const glow = state === "running" ? "run" : state === "approval" ? "wait" : "off";
  const spring = bake(springs.snappy);
  const style = {
    "--island-spring": spring.easing,
    "--island-spring-duration": `${spring.duration}ms`,
  } as CSSProperties;
  const pressable =
    "transition-[background-color,border-color,color,opacity,scale] duration-(--island-spring-duration) ease-(--island-spring) active:scale-[0.86]";

  const pickerKey = trigger ? trigger.kind : "none";
  const picker = trigger ? (
    <div className="flex max-h-72 min-h-0 flex-col overflow-hidden rounded-lg border border-border bg-bg-raised shadow-overlay">
      <AgentPicker
        id={pickerId}
        label={trigger.kind === "mode" ? strings.pickMode : strings.pickMention}
        empty={trigger.kind === "mode" ? strings.noModes : strings.noMentions}
        activeIndex={pickIndex}
        onHover={setPick}
        onPick={choose}
        items={
          trigger.kind === "mode"
            ? filteredModes.map((item) => ({
                id: item.id,
                title: `/${item.label}`,
                subtitle: item.description,
                selected: mode === item.id,
                trailing:
                  mode === item.id ? <Check className="size-4 shrink-0 text-accent-text" /> : null,
              }))
            : filteredMentions.map((item) => {
                const active = mentions.some((m) => m.id === item.id);
                return {
                  id: item.id,
                  title: item.label,
                  selected: active,
                  trailing: (
                    <span className="flex shrink-0 items-center gap-1.5 text-caption text-fg-subtle">
                      {item.kindLabel ?? item.kind}
                      {active ? <Check className="size-3.5 text-accent-text" /> : null}
                    </span>
                  ),
                };
              })
        }
        footer={
          <div className="flex shrink-0 items-center gap-4 border-t border-border bg-bg-sunken px-3 py-1.5 text-caption text-fg-subtle">
            <span className="flex items-center gap-1">
              <Kbd>↑</Kbd>
              <Kbd>↓</Kbd>
              {strings.navigate}
            </span>
            <span className="flex items-center gap-1">
              <Kbd>↵</Kbd>
              {strings.select}
            </span>
            <span className="ml-auto flex items-center gap-1">
              <Kbd>esc</Kbd>
            </span>
          </div>
        }
      />
    </div>
  ) : null;

  const actionKey = busy ? "stop" : "send";

  return (
    <div style={style} className={cx("relative flex flex-col gap-2", className)}>
      <div className="pointer-events-none absolute inset-x-0 bottom-full z-dropdown mb-2 [&>*]:pointer-events-auto">
        <Swap swapKey={pickerKey} variant="view" enterDelay={0} itemClassName="flex flex-col">
          {picker}
        </Swap>
      </div>

      <div ref={boxRef} className="relative">
        <RimLight mode={glow} glowRef={glowRef} geometry={rim} />
        <div
          aria-hidden
          className={cx(
            "pointer-events-none absolute inset-0 rounded-lg border bg-bg-raised bg-clip-padding",
            "transition-[background-color,border-color] duration-500 ease-[cubic-bezier(0.33,0,0.25,1)]",
            glow !== "off" ? "border-transparent" : "border-border-strong",
          )}
        />
        <div className="relative flex flex-col gap-1.5 p-2">
          {chips.length > 0 ? (
            <div className="flex flex-wrap items-center gap-1.5 px-1 pt-0.5">
              <FoldChips items={chips} />
            </div>
          ) : null}
          <textarea
            ref={textRef}
            rows={1}
            value={value}
            disabled={disabled}
            onChange={(event) => {
              setValue(event.target.value);
              sync();
            }}
            onKeyDown={onKeyDown}
            onClick={sync}
            onKeyUp={(event) => {
              if (["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) sync();
            }}
            onBlur={() => setTrigger(null)}
            placeholder={
              placeholder ?? (modeOption ? strings.composerMode(modeOption.label) : strings.prompt)
            }
            aria-label={strings.composer}
            aria-autocomplete="list"
            aria-expanded={trigger !== null}
            aria-controls={trigger ? pickerId : undefined}
            aria-activedescendant={trigger && count > 0 ? `${pickerId}-${pickIndex}` : undefined}
            className="max-h-35 min-h-9 w-full resize-none bg-transparent px-1.5 py-1.5 text-body text-fg placeholder:text-fg-faint focus:outline-none disabled:cursor-not-allowed disabled:text-fg-faint"
          />
          <div className="flex items-center gap-1">
            <button
              type="button"
              aria-label={strings.pickMode}
              title={strings.pickMode}
              aria-pressed={Boolean(mode)}
              disabled={disabled}
              onPointerDown={(event) => event.preventDefault()}
              onClick={() => openTrigger("/")}
              className={cx(
                "inline-flex size-7 items-center justify-center rounded-full text-fg-muted hover:bg-hover hover:text-fg disabled:pointer-events-none disabled:text-fg-faint",
                pressable,
                mode && "bg-accent-soft text-accent-text",
              )}
            >
              <Slash className="size-3.5" />
            </button>
            <button
              type="button"
              aria-label={strings.pickMention}
              title={strings.pickMention}
              disabled={disabled}
              onPointerDown={(event) => event.preventDefault()}
              onClick={() => openTrigger("@")}
              className={cx(
                "inline-flex size-7 items-center justify-center rounded-full text-fg-muted hover:bg-hover hover:text-fg disabled:pointer-events-none disabled:text-fg-faint",
                pressable,
              )}
            >
              <AtSign className="size-3.5" />
            </button>
            <div className="ml-auto">
              <Swap
                swapKey={actionKey}
                variant="icon"
                exitVariants={busy ? { send: "launch" } : undefined}
                className="place-items-center"
              >
                {busy ? (
                  <button
                    type="button"
                    onClick={onStop}
                    aria-label={strings.stop}
                    aria-busy={stopping || undefined}
                    disabled={stopping}
                    className={cx(
                      "inline-flex size-7 items-center justify-center rounded-full border border-border-strong bg-bg text-fg hover:bg-hover",
                      pressable,
                    )}
                  >
                    {stopping ? (
                      <Spinner size={12} label={null} />
                    ) : (
                      <Square className="size-3" fill="currentColor" />
                    )}
                  </button>
                ) : (
                  <button
                    type="button"
                    onClick={submit}
                    disabled={!canSend}
                    aria-label={strings.send}
                    className={cx(
                      "inline-flex size-7 items-center justify-center rounded-full border",
                      pressable,
                      canSend
                        ? "border-fg bg-fg text-ink-fg hover:opacity-90"
                        : "border-border bg-bg-sunken text-fg-faint",
                    )}
                  >
                    <ArrowUp
                      className={cx(
                        "size-4 transition-[translate,scale] duration-(--island-spring-duration) ease-(--island-spring)",
                        canSend ? "translate-y-0 scale-100" : "translate-y-px scale-90",
                      )}
                    />
                  </button>
                )}
              </Swap>
            </div>
          </div>
        </div>
      </div>
      {notice}
    </div>
  );
}
