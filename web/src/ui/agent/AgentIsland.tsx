import {
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useId,
  useImperativeHandle,
  useLayoutEffect,
  useRef,
  useState,
  type CSSProperties,
  type FormEvent,
  type KeyboardEvent,
  type ReactNode,
  type Ref,
} from "react";
import { ArrowUp, Check, ChevronDown, Search, Square, X } from "lucide-react";
import { Button } from "../button";
import { cx } from "../cx";
import { Icon } from "../icon";
import {
  REST,
  Swap,
  animatePose,
  bake,
  clamp,
  lerp,
  prefersReducedMotion,
  springs,
  useSpring,
  useStaggerIn,
} from "../spring";
import { AgentPicker } from "./AgentPicker";
import { FoldChips, type FoldChipItem } from "./FoldChips";
import {
  traceIcon,
  traceIconKey,
  type AgentContextItem,
  type AgentModeOption,
  type IslandMention,
  type IslandPhase,
  type IslandTraceBlock,
  type TraceView,
} from "./model";
import { RimLight, type RimGeometry } from "./RimLight";
import { useAgentStrings } from "./strings";

// The trace is the island's largest part and only appears once a run has
// started, so it is not part of first paint. It is fetched as soon as the
// island turns into the prompt, well before anything can expand into it.
const loadTraceStage = () => import("./TraceStage");
const TraceStage = lazy(() => loadTraceStage().then((module) => ({ default: module.TraceStage })));

const H_PILL = 36;
const H_EXPANDED = 256;
const R_PILL = H_PILL / 2;
const R_EXPANDED = 10;
/** Chips shown beside the prompt before the rest fold into a count. */
const VISIBLE_SCOPE = 2;

type TriggerKind = "mode" | "mention" | null;
type BodyKey = "none" | "mode" | "mention" | "approval" | "trace";
type MiddleKey = "search" | "prompt" | "running" | "approval" | "done";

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
  ref?: Ref<AgentIslandHandle>;
  phase: IslandPhase;
  /** Whether the container is in its fixed-height `expand` form. */
  expanded?: boolean;
  /** Initial trace body mode inside `expand` ("detail" = single trace, "list" = collapsed scrollable pills). */
  initialTraceView?: TraceView;
  /** Initial prompt text (useful for specimen states like `/` or `@`). */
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
  /** Without the assistant the island is only a search field. */
  agentAvailable?: boolean;
  /** Search field value; uncontrolled when `onSearchChange` is absent. */
  searchQuery?: string;
  /** Overrides the search field's placeholder and name (Music searches tracks). */
  searchLabel?: string;
  /** Shown at the right of an empty search field (the shortcut that focuses it). */
  searchHint?: ReactNode;
  /** Running step label. */
  runningStep?: IslandTraceBlock | null;
  stepProgress?: { current: number; total: number } | null;
  /** Trace history blocks for Done / Running / Approval. */
  blocks?: IslandTraceBlock[];
  /** Selected trace id. */
  selectedTraceId?: string | null;
  /** Render in flow (for static specimens) instead of floating absolutely from a 36px anchor. */
  inline?: boolean;
  /** Whether clicking outside auto-collapses (disable on static specimens). */
  dismissOnOutside?: boolean;
  /** Draws a step's body (rich text); plain text when absent. */
  renderBody?: (block: IslandTraceBlock) => ReactNode;
  onPhaseChange?: (next: IslandPhase) => void;
  onExpandedChange?: (open: boolean) => void;
  onSearchChange?: (value: string) => void;
  onSubmitSearch?: (value: string) => void;
  onSubmitPrompt?: (payload: AgentIslandSubmit) => void;
  onStop?: () => void;
  onSelectTrace?: (id: string) => void;
  onApprove?: (blockId: string, approved: boolean) => void;
  /** Offers to continue in the full assistant surface from the trace. */
  onOpenFull?: () => void;
  className?: string;
}

/**
 * The Search / Agent Island.
 *
 * One continuous surface with two physical forms, `pill` (36px) and `expand`
 * (256px). Its geometry is a live spring, not a CSS transition: it overshoots
 * once as it opens, settles flat as it closes, narrows a hair while it moves
 * fast, and turns around mid-flight without a seam when interrupted.
 *
 * Every slot that changes content — the left status, the middle line, the
 * right action, the body — swaps through blur and a short travel, with the
 * outgoing piece frozen as it was. A running agent draws a comet around the
 * rim; a pending approval breathes amber.
 */
export function AgentIsland({
  ref,
  phase,
  expanded = false,
  initialTraceView = "detail",
  initialPrompt = "",
  initialMode = null,
  initialMentions = [],
  modes = [],
  mentionOptions = [],
  context = [],
  onRemoveContext,
  agentAvailable = true,
  searchQuery = "",
  searchLabel,
  searchHint,
  runningStep = null,
  stepProgress = null,
  blocks = [],
  selectedTraceId = null,
  inline = false,
  dismissOnOutside = true,
  renderBody,
  onPhaseChange,
  onExpandedChange,
  onSearchChange,
  onSubmitSearch,
  onSubmitPrompt,
  onStop,
  onSelectTrace,
  onApprove,
  onOpenFull,
  className,
}: AgentIslandProps) {
  const strings = useAgentStrings();
  const pickerId = useId();
  const rootRef = useRef<HTMLDivElement>(null);
  const shellRef = useRef<HTMLDivElement>(null);
  const surfaceRef = useRef<HTMLDivElement>(null);
  const shadowRef = useRef<HTMLDivElement>(null);
  const glowRef = useRef<HTMLDivElement>(null);
  const rimGeometry = useRef<RimGeometry>({ width: 0, height: H_PILL, radius: R_PILL });
  const clipRef = useRef<HTMLDivElement>(null);
  const hairlineRef = useRef<HTMLDivElement>(null);
  const promptInput = useRef<HTMLInputElement | null>(null);
  const searchInput = useRef<HTMLInputElement | null>(null);
  const toggleBurstRef = useRef<HTMLSpanElement>(null);
  const toggleIconRef = useRef<HTMLSpanElement>(null);

  // Inputs are swapped with a frozen copy left behind; only a live node may own the ref.
  const setPromptInput = useCallback((node: HTMLInputElement | null) => {
    if (node) promptInput.current = node;
  }, []);
  const setSearchInput = useCallback((node: HTMLInputElement | null) => {
    if (node) searchInput.current = node;
  }, []);

  const [localSearch, setLocalSearch] = useState(searchQuery);
  const [prompt, setPrompt] = useState(initialPrompt);
  const [mode, setMode] = useState<string | null>(initialMode);
  const [mentions, setMentions] = useState<IslandMention[]>(initialMentions);
  const [traceView, setTraceView] = useState<TraceView>(initialTraceView);
  const [localSelectedId, setLocalSelectedId] = useState<string | null>(selectedTraceId);

  const currentSearch = onSearchChange ? searchQuery : localSearch;
  const setSearch = (next: string) => {
    if (onSearchChange) onSearchChange(next);
    else setLocalSearch(next);
  };

  const activeTraceId = selectedTraceId ?? localSelectedId ?? blocks[blocks.length - 1]?.id ?? null;
  const selectTrace = (id: string) => {
    setLocalSelectedId(id);
    onSelectTrace?.(id);
  };

  const isAgentActive = phase !== "search";

  useEffect(() => {
    if (isAgentActive) void loadTraceStage();
  }, [isAgentActive]);
  const canTypePrompt = phase === "agent" || (phase === "done" && expanded);
  const trigger = canTypePrompt ? activeTrigger(prompt) : { kind: null, query: "" };

  const isExpanded =
    phase === "approval" ||
    Boolean(trigger.kind) ||
    (expanded && (phase === "done" || phase === "running"));

  useImperativeHandle(
    ref,
    () => ({
      focus: () => {
        const input = phase === "search" ? searchInput.current : promptInput.current;
        input?.focus();
        if (phase === "search") input?.select();
      },
    }),
    [phase],
  );

  // ---- picker keyboard state ---------------------------------------------
  const pickerKey = `${trigger.kind}:${trigger.query}`;
  const [pick, setPick] = useState({ key: pickerKey, index: 0 });
  if (pick.key !== pickerKey) setPick({ key: pickerKey, index: 0 });
  const pickIndex = pick.key === pickerKey ? pick.index : 0;
  const setPickIndex = (index: number) => setPick({ key: pickerKey, index });

  const filteredModes = modes.filter(
    (m) =>
      !trigger.query ||
      m.label.toLowerCase().includes(trigger.query) ||
      m.id.toLowerCase().includes(trigger.query),
  );
  const filteredMentions = mentionOptions
    .filter(
      (m) =>
        !trigger.query ||
        m.label.toLowerCase().includes(trigger.query) ||
        (m.kindLabel ?? m.kind).toLowerCase().includes(trigger.query),
    )
    .slice(0, 40);

  const selectedTrace =
    blocks.find((b) => b.id === activeTraceId) ?? blocks[blocks.length - 1] ?? null;
  const approvalBlock =
    blocks.find((b) => b.kind === "approval" && b.status === "pending") ??
    (selectedTrace?.kind === "approval" ? selectedTrace : null);

  // ---- the shell's geometry: one spring ------------------------------------
  const height = useSpring(
    isExpanded ? H_EXPANDED : H_PILL,
    springs.morph,
    (h, velocity) => {
      const shell = shellRef.current;
      if (!shell) return;
      shell.style.height = `${h}px`;
      const p = clamp((h - H_PILL) / (H_EXPANDED - H_PILL), 0, 1);
      // Corners commit early: the pill stops reading as a pill almost at once.
      const radius = lerp(R_PILL, R_EXPANDED, Math.sqrt(p));
      // Fast travel narrows the surface a hair, as if the material conserved volume.
      const squash = 1 - clamp(Math.abs(velocity) / 120000, 0, 0.012);
      for (const el of [surfaceRef.current, shadowRef.current]) {
        if (el) el.style.borderRadius = `${radius}px`;
      }
      // Content lives inside the 1px rim on a concentric radius, so nothing it
      // paints (the trace card's opaque surface) can cover the border.
      if (clipRef.current) clipRef.current.style.borderRadius = `${radius - 1}px`;
      rimGeometry.current.height = h;
      rimGeometry.current.radius = radius;
      const transform = squash < 0.9999 ? `scaleX(${squash})` : "";
      for (const el of [surfaceRef.current, shadowRef.current, glowRef.current]) {
        if (el) el.style.transform = transform;
      }
      if (shadowRef.current) shadowRef.current.style.opacity = String(p);
      if (hairlineRef.current) hairlineRef.current.style.opacity = String(clamp(p * 1.6, 0, 1));
    },
    0.05,
  );

  // The rim light needs the shell's width; it only changes on resize.
  useLayoutEffect(() => {
    const shell = shellRef.current;
    if (!shell) return;
    const measure = () => {
      rimGeometry.current.width = shell.offsetWidth;
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(shell);
    return () => observer.disconnect();
  }, []);

  useLayoutEffect(() => {
    height.set(isExpanded ? H_EXPANDED : H_PILL, {
      config: isExpanded ? springs.morph : springs.settle,
    });
  }, [height, isExpanded]);

  // A nudge when the island needs attention or has something to show.
  const nudge = useSpring(
    0,
    springs.wobble,
    (value) => {
      const shell = shellRef.current;
      if (shell) shell.style.transform = Math.abs(value) > 0.0002 ? `scale(${1 + value})` : "";
    },
    0.0001,
  );
  const lastPhase = useRef(phase);
  useEffect(() => {
    const from = lastPhase.current;
    lastPhase.current = phase;
    if (from === phase) return;
    if (phase === "approval") nudge.impulse(0.55, springs.wobble);
    else if (phase === "done" && (from === "running" || from === "approval")) {
      nudge.impulse(0.32, springs.wobble);
    }
  }, [phase, nudge]);

  // The rim: a comet while running, a slow amber breath while waiting.
  const glowMode: "off" | "run" | "wait" =
    phase === "running" ? "run" : phase === "approval" ? "wait" : "off";

  // ---- dismissal --------------------------------------------------------
  useEffect(() => {
    if (!dismissOnOutside || !isExpanded || phase === "approval") return;
    const onPointerDown = (event: PointerEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) {
        if (trigger.kind) setPrompt((cur) => stripTrigger(cur));
        onExpandedChange?.(false);
      }
    };
    const onKeyDown = (event: globalThis.KeyboardEvent) => {
      if (event.key === "Escape") {
        if (trigger.kind) setPrompt((cur) => stripTrigger(cur));
        else onExpandedChange?.(false);
      }
    };
    window.addEventListener("pointerdown", onPointerDown);
    window.addEventListener("keydown", onKeyDown);
    return () => {
      window.removeEventListener("pointerdown", onPointerDown);
      window.removeEventListener("keydown", onKeyDown);
    };
  }, [dismissOnOutside, isExpanded, phase, trigger.kind, onExpandedChange]);

  // ---- actions ----------------------------------------------------------
  const celebrateToggle = () => {
    const burst = toggleBurstRef.current;
    const icon = toggleIconRef.current;
    if (prefersReducedMotion()) return;
    burst?.animate(
      [
        { opacity: 0.55, transform: "scale(1)" },
        { opacity: 0, transform: "scale(2.3)" },
      ],
      { duration: 620, easing: "cubic-bezier(0.2, 0, 0, 1)" },
    );
    if (icon) {
      animatePose(icon, { scale: 0.6, rotate: -28 }, REST, { spring: springs.wobble });
    }
  };

  const handleToggle = () => {
    if (phase === "search") {
      celebrateToggle();
      onPhaseChange?.("agent");
      onExpandedChange?.(false);
      window.setTimeout(() => promptInput.current?.focus(), 0);
    } else {
      onPhaseChange?.("search");
      onExpandedChange?.(false);
      setPrompt("");
      window.setTimeout(() => searchInput.current?.focus(), 0);
    }
  };

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (phase === "search") {
      onSubmitSearch?.(currentSearch);
      return;
    }
    if (!canTypePrompt) return;
    const clean = prompt.trim();
    if (!clean) return;
    onSubmitPrompt?.({ prompt: clean, mode, mentions });
    setPrompt("");
    // A mode and its mentions scope one turn; the next starts free.
    setMode(null);
    setMentions([]);
  };

  const toggleMention = (item: IslandMention) => {
    setMentions((prev) =>
      prev.some((m) => m.id === item.id) ? prev.filter((m) => m.id !== item.id) : [...prev, item],
    );
  };

  const pickMode = (index: number) => {
    const item = filteredModes[index];
    if (!item) return;
    setMode(item.id);
    setPrompt((cur) => stripTrigger(cur));
    promptInput.current?.focus();
  };

  const pickMention = (index: number) => {
    const item = filteredMentions[index];
    if (!item) return;
    toggleMention(item);
    setPrompt((cur) => stripTrigger(cur));
    promptInput.current?.focus();
  };

  const handleInputKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.nativeEvent.isComposing) return;
    if (trigger.kind) {
      const count = trigger.kind === "mode" ? filteredModes.length : filteredMentions.length;
      if (count > 0 && (event.key === "ArrowDown" || event.key === "ArrowUp")) {
        event.preventDefault();
        const step = event.key === "ArrowDown" ? 1 : -1;
        setPickIndex((pickIndex + step + count) % count);
        return;
      }
      if (count > 0 && (event.key === "Enter" || event.key === "Tab")) {
        event.preventDefault();
        if (trigger.kind === "mode") pickMode(pickIndex);
        else pickMention(pickIndex);
        return;
      }
      if (event.key === "Enter") {
        // An open menu with nothing in it must not send the half-typed trigger.
        event.preventDefault();
        return;
      }
    }
    if (event.key === "Backspace" && !prompt) {
      if (mentions.length > 0) setMentions((prev) => prev.slice(0, -1));
      else if (mode) setMode(null);
    }
  };

  const openTrace = () => {
    setTraceView("detail");
    onExpandedChange?.(true);
  };

  // ---- slot keys ----------------------------------------------------------
  const middleKey: MiddleKey =
    phase === "search"
      ? "search"
      : phase === "running"
        ? "running"
        : phase === "approval"
          ? "approval"
          : phase === "done" && !expanded
            ? "done"
            : "prompt";

  const rightKey =
    phase === "search"
      ? currentSearch
        ? "clear"
        : searchHint
          ? "hint"
          : "none"
      : phase === "running" || phase === "approval"
        ? "stop"
        : phase === "done" && (!expanded || !prompt.trim())
          ? "chevron"
          : "send";

  const leftKey =
    phase === "running" || phase === "approval" ? "status" : agentAvailable ? "toggle" : "glyph";
  const statusBlock = phase === "approval" ? approvalBlock : runningStep;

  const bodyKey: BodyKey = !isExpanded
    ? "none"
    : trigger.kind === "mode"
      ? "mode"
      : trigger.kind === "mention"
        ? "mention"
        : phase === "approval" && approvalBlock?.approval
          ? "approval"
          : blocks.length > 0
            ? "trace"
            : "none";

  // Everything rolls forward; only leaving the agent rolls back.
  const rowDirection = middleKey === "search" ? -1 : 1;

  // ---- chips ----------------------------------------------------------------
  const scope: FoldChipItem[] = [
    ...mentions.map((item) => ({
      key: `mention:${item.id}`,
      label: `@${item.label}`,
      removeLabel: strings.removeChip(item.label),
      onRemove: () => toggleMention(item),
    })),
    ...context.map((item) => ({
      key: `context:${item.id}`,
      label: item.label,
      removeLabel: strings.removeChip(item.label),
      onRemove: () => onRemoveContext?.(item.id),
    })),
  ];
  const modeLabel = modes.find((m) => m.id === mode)?.label ?? mode;
  const chipItems: FoldChipItem[] = [
    ...(mode
      ? [
          {
            key: `mode:${mode}`,
            label: `/${modeLabel}`,
            strong: true,
            removeLabel: strings.removeChip(modeLabel ?? mode),
            onRemove: () => setMode(null),
          },
        ]
      : []),
    ...scope.slice(0, VISIBLE_SCOPE),
  ];
  const overflow = Math.max(0, scope.length - VISIBLE_SCOPE);

  const spring = bake(springs.snappy);
  const rootStyle = {
    "--island-spring": spring.easing,
    "--island-spring-duration": `${spring.duration}ms`,
  } as CSSProperties;

  const searchName = searchLabel ?? strings.search;
  const pickerOpen = trigger.kind !== null;
  const activeOption =
    pickerOpen &&
    (trigger.kind === "mode" ? filteredModes.length : filteredMentions.length) > pickIndex
      ? `${pickerId}-${pickIndex}`
      : undefined;

  // ---- render -----------------------------------------------------------------
  const left =
    leftKey === "status" ? (
      <div className="inline-flex size-7 shrink-0 items-center justify-center rounded-full border border-border bg-bg">
        <Swap
          swapKey={traceIconKey(statusBlock, true)}
          variant="icon"
          className="size-4 place-items-center"
          itemClassName="grid place-items-center"
        >
          {traceIcon(statusBlock, true)}
        </Swap>
      </div>
    ) : leftKey === "glyph" ? (
      <span
        aria-hidden
        className="inline-flex size-7 shrink-0 items-center justify-center text-fg-subtle"
      >
        <Search className="size-4" />
      </span>
    ) : (
      <button
        type="button"
        onClick={handleToggle}
        aria-pressed={isAgentActive}
        aria-label={isAgentActive ? strings.deactivate : strings.activate}
        title={isAgentActive ? strings.deactivate : strings.activate}
        className={cx(
          "relative inline-flex size-7 shrink-0 items-center justify-center rounded-full border",
          "transition-[background-color,border-color,color,scale] duration-(--island-spring-duration) ease-(--island-spring) active:scale-[0.86]",
          isAgentActive
            ? "border-accent bg-accent-soft text-accent-text"
            : "border-border bg-bg-sunken text-fg-muted hover:border-border-strong hover:bg-hover hover:text-fg",
        )}
      >
        <span
          ref={toggleBurstRef}
          aria-hidden
          className="pointer-events-none absolute -inset-px rounded-full border border-accent opacity-0"
        />
        <span ref={toggleIconRef} className="inline-flex">
          <Icon name="assistant" size={16} />
        </span>
      </button>
    );

  const middle = (() => {
    switch (middleKey) {
      case "search":
        return (
          <input
            ref={setSearchInput}
            type="search"
            value={currentSearch}
            onChange={(event) => setSearch(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Escape") event.currentTarget.blur();
            }}
            placeholder={searchName}
            aria-label={searchName}
            className={cx(
              "w-full min-w-0 bg-transparent pr-2 text-body text-fg placeholder:text-fg-faint focus:outline-none",
              // The island draws its own clear button; hide WebKit's.
              "[&::-webkit-search-cancel-button]:appearance-none [&::-webkit-search-decoration]:appearance-none",
            )}
          />
        );
      case "running":
        return (
          <button
            type="button"
            onClick={() => onExpandedChange?.(!expanded)}
            aria-expanded={expanded}
            className="flex w-full min-w-0 items-center gap-2 text-left"
          >
            <Swap
              swapKey={runningStep?.meta ?? runningStep?.label ?? "working"}
              variant="roll"
              enterDelay={0}
              className="min-w-0 flex-1"
              itemClassName="truncate text-body font-medium text-fg"
            >
              {runningStep?.meta ?? runningStep?.label ?? strings.working}
            </Swap>
            {stepProgress ? (
              <span className="flex shrink-0 items-center gap-1 text-caption text-fg-subtle tabular-nums">
                <Swap swapKey={String(stepProgress.current)} variant="roll" enterDelay={0}>
                  {stepProgress.current}
                </Swap>
                <span>/</span>
                <span>{stepProgress.total}</span>
              </span>
            ) : null}
          </button>
        );
      case "approval":
        return (
          <span className="block truncate text-body font-medium text-fg">
            {strings.approvalRequired}
          </span>
        );
      case "done":
        return (
          <button
            type="button"
            onClick={openTrace}
            className="flex w-full min-w-0 items-center gap-2 text-left"
          >
            <span className="text-body font-medium text-fg">{strings.done}</span>
            {selectedTrace?.meta ? (
              <span className="truncate text-caption text-fg-subtle">{selectedTrace.meta}</span>
            ) : null}
          </button>
        );
      case "prompt":
        return (
          <div className="flex w-full min-w-0 items-center gap-1.5 overflow-hidden">
            <FoldChips items={chipItems} />
            <Swap swapKey={overflow > 0 ? `+${overflow}` : "none"} variant="roll" enterDelay={0}>
              {overflow > 0 ? (
                <span className="shrink-0 text-caption text-fg-subtle tabular-nums">
                  +{overflow}
                </span>
              ) : null}
            </Swap>
            <input
              ref={setPromptInput}
              value={prompt}
              onChange={(event) => setPrompt(event.target.value)}
              onKeyDown={handleInputKeyDown}
              placeholder={phase === "done" ? strings.followUp : strings.prompt}
              aria-label={phase === "done" ? strings.followUp : strings.prompt}
              role="combobox"
              aria-autocomplete="list"
              aria-expanded={pickerOpen}
              aria-controls={pickerOpen ? pickerId : undefined}
              aria-activedescendant={activeOption}
              className="min-w-0 flex-1 bg-transparent text-body text-fg placeholder:text-fg-faint focus:outline-none"
            />
          </div>
        );
    }
  })();

  const pressable =
    "transition-[background-color,border-color,color,opacity,scale] duration-(--island-spring-duration) ease-(--island-spring) active:scale-[0.86]";

  const right = (() => {
    switch (rightKey) {
      case "none":
        return null;
      case "hint":
        return <span className="inline-flex shrink-0 items-center pr-1.5">{searchHint}</span>;
      case "clear":
        return (
          <button
            type="button"
            onClick={() => {
              setSearch("");
              searchInput.current?.focus();
            }}
            aria-label={strings.clearSearch}
            className={cx(
              "inline-flex size-7 shrink-0 items-center justify-center rounded-full text-fg-muted hover:bg-hover hover:text-fg",
              pressable,
            )}
          >
            <X className="size-3.5" />
          </button>
        );
      case "stop":
        return (
          <button
            type="button"
            onClick={onStop}
            aria-label={strings.stop}
            className={cx(
              "inline-flex size-7 shrink-0 items-center justify-center rounded-full border border-border-strong bg-bg text-fg hover:bg-hover",
              pressable,
            )}
          >
            <Square className="size-3" fill="currentColor" />
          </button>
        );
      case "chevron":
        return (
          <button
            type="button"
            onClick={() => (expanded ? onExpandedChange?.(false) : openTrace())}
            aria-label={expanded ? strings.collapse : strings.expand}
            aria-expanded={expanded}
            className={cx(
              "inline-flex size-7 shrink-0 items-center justify-center rounded-full border border-border-strong bg-bg-sunken text-fg-muted hover:bg-hover hover:text-fg",
              pressable,
            )}
          >
            <ChevronDown
              className={cx(
                "size-4 transition-[rotate] duration-(--island-spring-duration) ease-(--island-spring)",
                expanded && "rotate-180",
              )}
            />
          </button>
        );
      case "send": {
        const ready = Boolean(prompt.trim());
        return (
          <button
            type="submit"
            disabled={!ready}
            aria-label={strings.send}
            className={cx(
              "inline-flex size-7 shrink-0 items-center justify-center rounded-full border",
              pressable,
              ready
                ? "border-fg bg-fg text-ink-fg hover:opacity-90"
                : "border-border bg-bg-sunken text-fg-faint",
            )}
          >
            <ArrowUp
              className={cx(
                "size-4 transition-[translate,scale] duration-(--island-spring-duration) ease-(--island-spring)",
                ready ? "translate-y-0 scale-100" : "translate-y-px scale-90",
              )}
            />
          </button>
        );
      }
    }
  })();

  const body = (() => {
    switch (bodyKey) {
      case "none":
        return null;
      case "mode":
        return (
          <AgentPicker
            id={pickerId}
            label={strings.modes}
            empty={strings.noModes}
            activeIndex={pickIndex}
            onHover={setPickIndex}
            onPick={pickMode}
            items={filteredModes.map((item) => ({
              id: item.id,
              title: `/${item.label}`,
              subtitle: item.description,
              selected: mode === item.id,
              trailing:
                mode === item.id ? <Check className="size-4 shrink-0 text-accent-text" /> : null,
            }))}
          />
        );
      case "mention":
        return (
          <AgentPicker
            id={pickerId}
            label={strings.mentions}
            empty={strings.noMentions}
            activeIndex={pickIndex}
            onHover={setPickIndex}
            onPick={pickMention}
            items={filteredMentions.map((item) => {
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
            })}
          />
        );
      case "approval":
        return approvalBlock ? <ApprovalView block={approvalBlock} onApprove={onApprove} /> : null;
      case "trace":
        return (
          <Suspense fallback={null}>
            <TraceStage
              blocks={blocks}
              selectedId={selectedTrace?.id ?? null}
              view={traceView}
              onSelect={selectTrace}
              onViewChange={setTraceView}
              renderBody={renderBody}
              onOpenFull={onOpenFull}
            />
          </Suspense>
        );
    }
  })();

  const surfaceTone = isExpanded
    ? "border-border-strong bg-bg-raised"
    : phase === "running"
      ? "border-border-strong bg-bg-sunken"
      : isAgentActive
        ? "border-accent bg-bg"
        : "border-border-strong bg-bg";

  const shell = (
    <div ref={shellRef} className="relative w-full" style={{ height: H_PILL }}>
      <div
        ref={shadowRef}
        aria-hidden
        className="pointer-events-none absolute inset-0 shadow-overlay"
        style={{ opacity: 0, borderRadius: R_PILL }}
      />
      <RimLight mode={glowMode} glowRef={glowRef} geometry={rimGeometry} />
      <div
        ref={surfaceRef}
        aria-hidden
        className={cx(
          "pointer-events-none absolute inset-0 border bg-clip-padding",
          // As slow and soft as the rim light fading under it, so the two settle together.
          "transition-[background-color,border-color] duration-500 ease-[cubic-bezier(0.33,0,0.25,1)]",
          surfaceTone,
          // While lit, the border steps aside so the light behind it is the rim.
          glowMode !== "off" && "border-transparent",
        )}
        style={{ borderRadius: R_PILL }}
      />
      <div
        ref={clipRef}
        className="absolute inset-px flex flex-col overflow-hidden"
        style={{ borderRadius: R_PILL - 1 }}
      >
        <form
          role={phase === "search" ? "search" : undefined}
          onSubmit={handleSubmit}
          className="flex h-[34px] shrink-0 items-center gap-2 px-1"
        >
          <Swap swapKey={leftKey} variant="icon" className="shrink-0 place-items-center">
            {left}
          </Swap>
          <Swap
            swapKey={middleKey}
            direction={rowDirection}
            className="min-w-0 flex-1 items-center"
            itemClassName="flex min-w-0 items-center"
          >
            {middle}
          </Swap>
          <Swap
            swapKey={rightKey}
            variant="icon"
            direction={rowDirection}
            exitVariants={phase === "running" ? { send: "launch" } : undefined}
            className="shrink-0 place-items-center"
          >
            {right}
          </Swap>
        </form>
        <div
          ref={hairlineRef}
          aria-hidden
          className="pointer-events-none h-px shrink-0 bg-border"
          style={{ opacity: 0 }}
        />
        <div className="relative min-h-0 flex-1">
          <Swap
            swapKey={bodyKey}
            variant="view"
            enterDelay={70}
            className="absolute inset-0"
            itemClassName="flex min-h-0 flex-col"
          >
            {body}
          </Swap>
        </div>
      </div>
    </div>
  );

  if (inline) {
    return (
      <div ref={rootRef} style={rootStyle} className={cx("w-full", className)}>
        {shell}
      </div>
    );
  }

  return (
    <div ref={rootRef} style={rootStyle} className={cx("relative h-9 w-full", className)}>
      <div className="absolute inset-x-0 top-0 z-dropdown">{shell}</div>
    </div>
  );
}

// ---------------------------------------------------------------------------

function ApprovalView({
  block,
  onApprove,
}: {
  block: IslandTraceBlock;
  onApprove?: (blockId: string, approved: boolean) => void;
}) {
  const strings = useAgentStrings();
  const ref = useRef<HTMLDivElement>(null);
  useStaggerIn(ref, block.id, { from: { opacity: 0, y: 8, blur: 5 }, step: 45, delay: 90 });
  if (!block.approval) return null;
  return (
    <div ref={ref} className="flex min-h-0 flex-1 flex-col justify-between p-4">
      <div className="space-y-1.5 overflow-y-auto overscroll-contain">
        <span data-stagger className="block text-label text-warning">
          {strings.approvalRequired}
        </span>
        <p data-stagger className="text-title text-fg">
          {block.approval.title}
        </p>
        {block.approval.detail ? (
          <p data-stagger className="text-body text-fg-muted">
            {block.approval.detail}
          </p>
        ) : null}
      </div>
      <div data-stagger className="flex items-center justify-end gap-2 pt-2">
        <Button size="sm" variant="outline" onClick={() => onApprove?.(block.id, false)}>
          {strings.cancel}
        </Button>
        <Button size="sm" variant="ink" onClick={() => onApprove?.(block.id, true)}>
          {block.approval.confirmLabel}
        </Button>
      </div>
    </div>
  );
}
