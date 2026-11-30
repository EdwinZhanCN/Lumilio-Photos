import { useCallback, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { AtSign, ChevronRight, Send, Sparkles, Square } from "lucide-react";
import { Alert, cx, IconButton, Kbd, Textarea } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { $api } from "@/lib/http-commons/queryClient";
import { useAlbumOptions } from "@/lib/albums/useAlbumOptions";
import { useAssetFilterOptions } from "@/features/assets";
import { useCapabilities } from "@/lib/capabilities/useCapabilities";
import {
  createMentionSources,
  getEntitiesForType,
  type MentionEntity,
  type MentionPayload,
  type MentionType,
} from "../../modules/mentions/mentionSources";
import { useSlashMacros, type SlashMacro } from "../../modules/slash/slashMacros";
import type { AgentMode } from "../../model/chatTypes";
import { ScopeChip } from "./ScopeChip";

const MAX_TEXTAREA_HEIGHT = 140;

/** Two-level mention machine, mirroring the legacy RichInput phases:
 *  IDLE → (type "@") → "type"  → (pick type) → "entity"
 *  IDLE → (type "/") → "command"
 * `start` is the index of the trigger char; `query` is the text after it. */
type Menu =
  | { kind: "idle" }
  | { kind: "type"; start: number; query: string }
  | { kind: "entity"; activeType: MentionType; start: number; query: string }
  | { kind: "command"; start: number; query: string };

type MenuItem =
  | { kind: "type"; type: MentionType; label: string }
  | { kind: "entity"; entity: MentionEntity }
  | { kind: "macro"; macro: SlashMacro };

/** The @ or / token immediately before the caret (no whitespace in it). */
function activeTrigger(
  text: string,
  caret: number,
): { char: "@" | "/"; start: number; query: string } | null {
  for (let i = caret - 1; i >= 0; i--) {
    const ch = text[i];
    if (ch === "@" || ch === "/") {
      if (i === 0 || /\s/.test(text[i - 1])) {
        const query = text.slice(i + 1, caret);
        if (/\s/.test(query)) return null;
        return { char: ch, start: i, query };
      }
      return null;
    }
    if (/\s/.test(ch)) return null;
  }
  return null;
}

type MentionInputProps = {
  isGenerating: boolean;
  awaitingConfirmation: boolean;
  isStopping: boolean;
  disabled?: boolean;
  placeholder?: string;
  /** One-turn agent mode owned by the parent (null = free mode). */
  activeMode: Exclude<AgentMode, "free"> | null;
  /** Set/clear the next-turn mode (e.g. picking a quick action). */
  onSetMode: (mode: Exclude<AgentMode, "free"> | null) => void;
  onSubmit: (query: string, mentions: MentionPayload[]) => void;
  onStop: () => void;
};

export function MentionInput({
  isGenerating,
  awaitingConfirmation,
  isStopping,
  disabled = false,
  placeholder,
  activeMode,
  onSetMode,
  onSubmit,
  onStop,
}: MentionInputProps) {
  const { t } = useI18n();
  const SLASH_MACROS = useSlashMacros();
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const pendingCaretRef = useRef<number | null>(null);

  const [value, setValue] = useState("");
  const [mentions, setMentions] = useState<MentionPayload[]>([]);
  const [menu, setMenu] = useState<Menu>({ kind: "idle" });
  const [selectedIndex, setSelectedIndex] = useState(0);

  const peopleQuery = $api.useQuery("get", "/api/v1/people", {
    params: { query: { limit: 200, offset: 0 } },
  });
  const albumsQuery = useAlbumOptions();
  // Pins live behind the LLM-agent gate; when the agent is disabled the endpoint
  // returns 404 and would otherwise trip React Query's default retry loop on
  // every mount. Gate the query on the (cached) capabilities flag instead.
  const capabilitiesQuery = useCapabilities();
  const { capabilities } = capabilitiesQuery;
  const agentEnabled = capabilities?.llm?.agentEnabled ?? false;
  const pinsQuery = $api.useQuery(
    "get",
    "/api/v1/agent/pins",
    {},
    {
      enabled: agentEnabled,
      retry: false,
    },
  );
  const filterOptionsQuery = useAssetFilterOptions();

  const sources = useMemo(
    () =>
      createMentionSources({
        people: peopleQuery.data?.people ?? [],
        albums: albumsQuery.data?.albums ?? [],
        pins: pinsQuery.data ?? [],
        cameras: filterOptionsQuery.data?.camera_models ?? [],
        lenses: filterOptionsQuery.data?.lenses ?? [],
      }),
    [peopleQuery.data, albumsQuery.data, pinsQuery.data, filterOptionsQuery.data],
  );

  const mentionTypes = useMemo<{ type: MentionType; label: string }[]>(
    () => [
      { type: "person", label: t("lumilio.mention.person", "Person") },
      { type: "album", label: t("lumilio.mention.album", "Album") },
      { type: "pin", label: t("lumilio.mention.pin", "Pin") },
      { type: "camera", label: t("lumilio.mention.camera", "Camera") },
      { type: "lens", label: t("lumilio.mention.lens", "Lens") },
    ],
    [t],
  );

  const items = useMemo<MenuItem[]>(() => {
    if (menu.kind === "type") {
      const q = menu.query.toLowerCase();
      return mentionTypes
        .filter((mt) => !q || mt.label.toLowerCase().includes(q))
        .map((mt) => ({ kind: "type" as const, type: mt.type, label: mt.label }));
    }
    if (menu.kind === "entity") {
      return getEntitiesForType(sources, menu.activeType, menu.query).map((entity) => ({
        kind: "entity" as const,
        entity,
      }));
    }
    if (menu.kind === "command") {
      const q = menu.query.toLowerCase();
      return SLASH_MACROS.filter((m) => m.label.toLowerCase().includes(q) || m.id.includes(q)).map(
        (macro) => ({ kind: "macro" as const, macro }),
      );
    }
    return [];
  }, [menu, mentionTypes, sources, SLASH_MACROS]);

  const menuOpen = menu.kind !== "idle";
  const safeIndex = items.length ? Math.min(selectedIndex, items.length - 1) : 0;

  useLayoutEffect(() => {
    if (pendingCaretRef.current !== null && textareaRef.current) {
      const pos = pendingCaretRef.current;
      pendingCaretRef.current = null;
      textareaRef.current.focus();
      textareaRef.current.setSelectionRange(pos, pos);
    }
    if (textareaRef.current) {
      textareaRef.current.style.height = "auto";
      textareaRef.current.style.height = `${Math.min(
        textareaRef.current.scrollHeight,
        MAX_TEXTAREA_HEIGHT,
      )}px`;
    }
  }, [value]);

  /** Recompute the menu from the caret, preserving an active entity phase. */
  const syncMenu = useCallback(() => {
    const el = textareaRef.current;
    if (!el) return;
    const caret = el.selectionStart ?? el.value.length;
    const trig = activeTrigger(el.value, caret);
    setMenu((prev) => {
      if (!trig) return { kind: "idle" };
      if (trig.char === "/") {
        return { kind: "command", start: trig.start, query: trig.query };
      }
      // "@": keep the entity phase if we're still on the same trigger token.
      if (prev.kind === "entity" && prev.start === trig.start) {
        return { ...prev, query: trig.query };
      }
      return { kind: "type", start: trig.start, query: trig.query };
    });
    setSelectedIndex(0);
  }, []);

  const handleChange = useCallback(() => {
    const el = textareaRef.current;
    if (!el) return;
    setValue(el.value);
    syncMenu();
  }, [syncMenu]);

  /** Insert a trigger char at the caret and open its menu — used by the
   * toolbar buttons so they share the exact typing flow (type-to-filter,
   * caret tracking) instead of a separate code path. */
  const openTrigger = useCallback(
    (char: "@" | "/") => {
      if (disabled) return;
      const el = textareaRef.current;
      const caret = el?.selectionStart ?? value.length;
      const needsSpace = caret > 0 && !/\s/.test(value[caret - 1] ?? "");
      const insert = `${needsSpace ? " " : ""}${char}`;
      const triggerIdx = caret + insert.length - 1;
      setValue(value.slice(0, caret) + insert + value.slice(caret));
      pendingCaretRef.current = triggerIdx + 1;
      setMenu(
        char === "/"
          ? { kind: "command", start: triggerIdx, query: "" }
          : { kind: "type", start: triggerIdx, query: "" },
      );
      setSelectedIndex(0);
    },
    [disabled, value],
  );

  /** Close the menu; when `strip`, also remove the in-progress trigger token
   * (so Escape cancels the "@…" / "/…" the user was composing). */
  const closeMenu = useCallback(
    (strip: boolean) => {
      setMenu((m) => {
        if (strip && m.kind !== "idle") {
          const ch = value[m.start];
          if (ch === "@" || ch === "/") {
            const caret = textareaRef.current?.selectionStart ?? value.length;
            const end = Math.max(caret, m.start + 1);
            setValue(value.slice(0, m.start) + value.slice(end));
            pendingCaretRef.current = m.start;
          }
        }
        return { kind: "idle" };
      });
    },
    [value],
  );

  const submit = useCallback(() => {
    const text = value.replace(/\s+/g, " ").trim();
    if (!text || disabled || isGenerating || awaitingConfirmation) return;
    onSubmit(text, mentions);
    setValue("");
    setMentions([]);
    setMenu({ kind: "idle" });
  }, [value, mentions, disabled, isGenerating, awaitingConfirmation, onSubmit]);

  const choose = useCallback(
    (item: MenuItem) => {
      if (menu.kind === "idle") return;

      // First level: pick a mention type → drop into the entity sub-menu,
      // clearing whatever was typed after "@" so the entity query starts fresh.
      if (item.kind === "type") {
        const start = menu.start;
        const caret = textareaRef.current?.selectionStart ?? value.length;
        const next = value.slice(0, start + 1) + value.slice(caret);
        setValue(next);
        pendingCaretRef.current = start + 1;
        setMenu({ kind: "entity", activeType: item.type, start, query: "" });
        setSelectedIndex(0);
        return;
      }

      // Quick action: set the next-turn mode (parent-owned). Strip the "/query"
      // trigger token; never insert a template — picking a mode only constrains
      // the agent, the user types their own request.
      if (item.kind === "macro") {
        onSetMode(item.macro.mode);
        if (menu.kind === "command" && value[menu.start] === "/") {
          const caret = textareaRef.current?.selectionStart ?? value.length;
          setValue(value.slice(0, menu.start) + value.slice(caret));
          pendingCaretRef.current = menu.start;
        }
        setMenu({ kind: "idle" });
        return;
      }

      // Second level (entity): remove the trigger token and keep the entity as
      // an explicit chip. The payload is authoritative; labels in free text are
      // never parsed back into identity.
      const start = menu.start;
      const caret = textareaRef.current?.selectionStart ?? value.length;
      const before = value.slice(0, start);
      const after = value.slice(caret);
      const joiner = before && after && !/\s$/.test(before) && !/^\s/.test(after) ? " " : "";
      setValue(before + joiner + after);
      pendingCaretRef.current = before.length + joiner.length;
      setMentions((prev) =>
        prev.some((m) => m.id === item.entity.id && m.type === item.entity.type)
          ? prev
          : [
              ...prev,
              {
                type: item.entity.type,
                id: item.entity.id,
                label: item.entity.label,
              },
            ],
      );
      setMenu({ kind: "idle" });
    },
    [menu, value, onSetMode],
  );

  const handleKeyDown = useCallback(
    (e: KeyboardEvent<HTMLTextAreaElement>) => {
      if (e.nativeEvent.isComposing) return;
      if (menuOpen) {
        if (e.key === "Escape") {
          e.preventDefault();
          closeMenu(true);
          return;
        }
        if (items.length > 0) {
          if (e.key === "ArrowDown") {
            e.preventDefault();
            setSelectedIndex((i) => (i + 1) % items.length);
            return;
          }
          if (e.key === "ArrowUp") {
            e.preventDefault();
            setSelectedIndex((i) => (i - 1 + items.length) % items.length);
            return;
          }
          if (e.key === "Enter" || e.key === "Tab") {
            e.preventDefault();
            choose(items[safeIndex]);
            return;
          }
        } else if (e.key === "Enter" || e.key === "Tab") {
          // Menu open but empty — swallow so we don't accidentally submit.
          e.preventDefault();
          return;
        }
      }
      if (e.key === "Enter" && !e.shiftKey) {
        e.preventDefault();
        submit();
      }
    },
    [menuOpen, items, safeIndex, choose, submit, closeMenu],
  );

  const mentionSourcesFailed =
    peopleQuery.isError ||
    albumsQuery.isError ||
    pinsQuery.isError ||
    filterOptionsQuery.isError ||
    capabilitiesQuery.isError;

  const removeMention = useCallback((type: MentionType, id: string) => {
    setMentions((current) =>
      current.filter((mention) => mention.type !== type || mention.id !== id),
    );
  }, []);

  const activeModeLabel = SLASH_MACROS.find((m) => m.mode === activeMode)?.label;
  const resolvedPlaceholder =
    placeholder ??
    (activeMode
      ? t("lumilio.input.modePrompt", {
          defaultValue: "Continue in {{mode}} mode…",
          mode: activeModeLabel ?? activeMode,
        })
      : t("lumilio.input.prompt"));

  const menuHeader =
    menu.kind === "command"
      ? t("lumilio.mention.quickActions", "Quick Actions")
      : menu.kind === "entity"
        ? mentionTypes.find((m) => m.type === menu.activeType)?.label
        : t("lumilio.mention.mention", "Mention");

  const canStop = isGenerating || awaitingConfirmation;
  const canSend = !disabled && !canStop && value.trim().length > 0;
  const typeLabel = (type: MentionType) => mentionTypes.find((m) => m.type === type)?.label;

  return (
    <div className="relative flex flex-col gap-2">
      {mentions.length > 0 && (
        <div
          className="flex flex-wrap gap-1.5"
          role="group"
          aria-label={t("lumilio.mention.selected", "Selected mentions")}
        >
          {mentions.map((mention) => (
            <ScopeChip
              key={`${mention.type}:${mention.id}`}
              removeLabel={t("lumilio.mention.remove", {
                defaultValue: "Remove mention {{label}}",
                label: mention.label,
              })}
              onRemove={() => removeMention(mention.type, mention.id)}
            >
              {mention.label}
            </ScopeChip>
          ))}
        </div>
      )}
      {mentionSourcesFailed && (
        <Alert tone="warning">
          {t(
            "lumilio.mention.partialFailure",
            "Some mention sources are unavailable. Existing selections can still be sent.",
          )}
        </Alert>
      )}
      {menuOpen && (
        <div
          className="absolute inset-x-0 bottom-full z-dropdown mb-2 overflow-hidden rounded-lg border border-border bg-bg-raised shadow-overlay"
          role="listbox"
          aria-label={menuHeader}
        >
          <div className="px-3 pt-2 pb-1 text-label text-fg-subtle">{menuHeader}</div>
          {items.length === 0 && (
            <div className="px-3 py-3 text-body text-fg-muted">
              {t("lumilio.mention.noResults", "No results")}
            </div>
          )}
          {items.length > 0 && (
            <ul className="max-h-64 overflow-y-auto p-1" role="presentation">
              {items.map((item, index) => {
                const active = index === safeIndex;
                const key =
                  item.kind === "type"
                    ? `t:${item.type}`
                    : item.kind === "entity"
                      ? `e:${item.entity.type}:${item.entity.id}`
                      : `c:${item.macro.id}`;
                const label =
                  item.kind === "type"
                    ? item.label
                    : item.kind === "entity"
                      ? item.entity.label
                      : item.macro.label;
                const caption =
                  item.kind === "macro"
                    ? item.macro.description
                    : item.kind === "entity"
                      ? typeLabel(item.entity.type)
                      : null;
                return (
                  <li key={key}>
                    <button
                      type="button"
                      role="option"
                      aria-selected={active}
                      tabIndex={-1}
                      className={cx(
                        "flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left",
                        "transition-[background-color] duration-fast ease-enter",
                        active ? "bg-hover" : "hover:bg-hover",
                      )}
                      onMouseEnter={() => setSelectedIndex(index)}
                      onMouseDown={(e) => {
                        e.preventDefault();
                        choose(item);
                      }}
                    >
                      <span className="min-w-0 flex-1">
                        <span className="block truncate text-body font-medium text-fg">
                          {label}
                        </span>
                        {caption && (
                          <span className="block truncate text-caption text-fg-subtle">
                            {caption}
                          </span>
                        )}
                      </span>
                      {item.kind === "type" && (
                        <ChevronRight size={16} className="shrink-0 text-fg-subtle" aria-hidden />
                      )}
                    </button>
                  </li>
                );
              })}
            </ul>
          )}
          <div className="flex items-center gap-4 border-t border-border bg-bg-sunken px-3 py-1.5 text-caption text-fg-subtle">
            <span className="flex items-center gap-1">
              <Kbd>↑</Kbd>
              <Kbd>↓</Kbd>
              {t("lumilio.mention.navigate", "Navigate")}
            </span>
            <span className="flex items-center gap-1">
              <Kbd>↵</Kbd>
              {t("lumilio.mention.select", "Select")}
            </span>
            <span className="ml-auto flex items-center gap-1">
              <Kbd>esc</Kbd>
            </span>
          </div>
        </div>
      )}

      <Textarea
        ref={textareaRef}
        rows={1}
        value={value}
        disabled={disabled}
        onChange={handleChange}
        onKeyDown={handleKeyDown}
        onClick={syncMenu}
        onKeyUp={(e) => {
          if (["ArrowLeft", "ArrowRight", "Home", "End"].includes(e.key)) syncMenu();
        }}
        placeholder={resolvedPlaceholder}
        aria-label={t("lumilio.input.label", "Message to the assistant")}
        className="max-h-35 min-h-10 resize-none"
      />
      <div className="flex items-center gap-1">
        <IconButton
          label={t("lumilio.mention.quickActions", "Quick Actions")}
          icon={<Sparkles />}
          pressed={Boolean(activeMode)}
          disabled={disabled}
          onClick={() => openTrigger("/")}
        />
        <IconButton
          label={t("lumilio.mention.mention", "Mention")}
          icon={<AtSign />}
          disabled={disabled}
          onClick={() => openTrigger("@")}
        />
        <IconButton
          className="ml-auto"
          variant={canStop ? "outline" : "ink"}
          label={
            canStop ? t("lumilio.input.stop", "Stop generation") : t("lumilio.input.send", "Send")
          }
          icon={canStop ? <Square fill="currentColor" /> : <Send />}
          pending={isStopping}
          disabled={canStop ? false : !canSend}
          onClick={canStop ? onStop : submit}
        />
      </div>
    </div>
  );
}
