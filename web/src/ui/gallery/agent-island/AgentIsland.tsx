import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type CSSProperties,
  type FormEvent,
  type KeyboardEvent,
  type ReactNode,
  type RefObject,
} from "react";
import { ArrowUp, Check, ChevronDown, Square, X } from "lucide-react";
import { Button, Icon, cx } from "../..";
import { IslandPicker } from "./IslandPicker";
import { TraceStage } from "./TraceStage";
import {
  ISLAND_MENTIONS,
  ISLAND_MODES,
  SAMPLE_APPROVAL,
  traceIcon,
  traceIconKey,
  type AgentModeId,
  type IslandMention,
  type IslandPhase,
  type IslandTraceBlock,
  type TraceView,
} from "./model";
import {
  EXIT_EASING,
  REST,
  Swap,
  animatePose,
  usePresenceList,
  useStaggerIn,
} from "./motion/presence";
import { bake, clamp, lerp, prefersReducedMotion, springs } from "./motion/spring";
import { useSpring } from "./motion/useSpring";

export * from "./model";

const H_PILL = 36;
const H_EXPANDED = 256;
const R_PILL = H_PILL / 2;
const R_EXPANDED = 10;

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

export interface AgentIslandProps {
  /** Initial / controlled phase. */
  phase: IslandPhase;
  /** Whether the container is in its fixed-height `expand` form. */
  expanded?: boolean;
  /** Initial trace body mode inside `expand` ("detail" = single trace, "list" = collapsed scrollable pills). */
  initialTraceView?: TraceView;
  /** Initial prompt text (useful for specimen states like `/` or `@`). */
  initialPrompt?: string;
  /** Initial active mode chip. */
  initialMode?: AgentModeId | null;
  /** Initial active mention chips. */
  initialMentions?: IslandMention[];
  /** Search input value in plain search phase. */
  searchQuery?: string;
  /** Running step label & optional progress. */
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
  onPhaseChange?: (next: IslandPhase) => void;
  onExpandedChange?: (open: boolean) => void;
  onSearchChange?: (value: string) => void;
  onSubmitPrompt?: (payload: {
    prompt: string;
    mode: AgentModeId | null;
    mentions: IslandMention[];
  }) => void;
  onStop?: () => void;
  onSelectTrace?: (id: string) => void;
  onApprove?: (blockId: string, approved: boolean) => void;
  className?: string;
}

/**
 * The Lumilio Search / Agent Island.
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
  phase,
  expanded = false,
  initialTraceView = "detail",
  initialPrompt = "",
  initialMode = null,
  initialMentions = [],
  searchQuery = "",
  runningStep = null,
  stepProgress = null,
  blocks = [],
  selectedTraceId = null,
  inline = false,
  dismissOnOutside = true,
  onPhaseChange,
  onExpandedChange,
  onSearchChange,
  onSubmitPrompt,
  onStop,
  onSelectTrace,
  onApprove,
  className,
}: AgentIslandProps) {
  const rootRef = useRef<HTMLDivElement>(null);
  const shellRef = useRef<HTMLDivElement>(null);
  const surfaceRef = useRef<HTMLDivElement>(null);
  const shadowRef = useRef<HTMLDivElement>(null);
  const glowRef = useRef<HTMLDivElement>(null);
  const rimGeometry = useRef<RimGeometry>({ width: 0, height: H_PILL, radius: R_PILL });
  const clipRef = useRef<HTMLDivElement>(null);
  const hairlineRef = useRef<HTMLDivElement>(null);
  const promptInput = useRef<HTMLInputElement | null>(null);
  const toggleBurstRef = useRef<HTMLSpanElement>(null);
  const toggleIconRef = useRef<HTMLSpanElement>(null);

  // Inputs are swapped with a frozen copy left behind; only a live node may own the ref.
  const setPromptInput = useCallback((node: HTMLInputElement | null) => {
    if (node) promptInput.current = node;
  }, []);

  const [localSearch, setLocalSearch] = useState(searchQuery);
  const [prompt, setPrompt] = useState(initialPrompt);
  const [mode, setMode] = useState<AgentModeId | null>(initialMode);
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
  const canTypePrompt = phase === "agent" || (phase === "done" && expanded);
  const trigger = canTypePrompt ? activeTrigger(prompt) : { kind: null, query: "" };

  const isExpanded =
    phase === "approval" ||
    Boolean(trigger.kind) ||
    (expanded && (phase === "done" || phase === "running"));

  // ---- picker keyboard state ---------------------------------------------
  const pickerKey = `${trigger.kind}:${trigger.query}`;
  const [pick, setPick] = useState({ key: pickerKey, index: 0 });
  if (pick.key !== pickerKey) setPick({ key: pickerKey, index: 0 });
  const pickIndex = pick.key === pickerKey ? pick.index : 0;
  const setPickIndex = (index: number) => setPick({ key: pickerKey, index });

  const filteredModes = ISLAND_MODES.filter(
    (m) =>
      !trigger.query ||
      m.label.toLowerCase().includes(trigger.query) ||
      m.id.includes(trigger.query),
  );
  const filteredMentions = ISLAND_MENTIONS.filter(
    (m) =>
      !trigger.query ||
      m.label.toLowerCase().includes(trigger.query) ||
      m.kind.toLowerCase().includes(trigger.query),
  );

  const selectedTrace =
    blocks.find((b) => b.id === activeTraceId) ?? blocks[blocks.length - 1] ?? null;
  const approvalBlock =
    blocks.find((b) => b.kind === "approval" && b.status === "pending") ??
    (selectedTrace?.kind === "approval" ? selectedTrace : SAMPLE_APPROVAL);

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
    }
  };

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (!canTypePrompt) return;
    const clean = prompt.trim();
    if (!clean) return;
    onSubmitPrompt?.({ prompt: clean, mode, mentions });
    setPrompt("");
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
        : "none"
      : phase === "running" || phase === "approval"
        ? "stop"
        : phase === "done" && (!expanded || !prompt.trim())
          ? "chevron"
          : "send";

  const leftKey = phase === "running" || phase === "approval" ? "status" : "toggle";
  const statusBlock = phase === "approval" ? approvalBlock : runningStep;

  const bodyKey: BodyKey = !isExpanded
    ? "none"
    : trigger.kind === "mode"
      ? "mode"
      : trigger.kind === "mention"
        ? "mention"
        : phase === "approval"
          ? "approval"
          : blocks.length > 0
            ? "trace"
            : "none";

  // Everything rolls forward; only leaving the agent rolls back.
  const rowDirection = middleKey === "search" ? -1 : 1;

  // ---- chips ----------------------------------------------------------------
  const chipItems: ChipItem[] = [
    ...(mode
      ? [{ key: `mode:${mode}`, label: `/${mode}`, strong: true, onRemove: () => setMode(null) }]
      : []),
    ...mentions.slice(0, 2).map((item) => ({
      key: `mention:${item.id}`,
      label: `@${item.label}`,
      strong: false,
      onRemove: () => toggleMention(item),
    })),
  ];
  const overflow = Math.max(0, mentions.length - 2);

  const spring = bake(springs.snappy);
  const rootStyle = {
    "--island-spring": spring.easing,
    "--island-spring-duration": `${spring.duration}ms`,
  } as CSSProperties;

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
    ) : (
      <button
        type="button"
        onClick={handleToggle}
        aria-pressed={isAgentActive}
        aria-label={isAgentActive ? "Exit Agent mode" : "Activate Agent mode"}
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
            type="search"
            value={currentSearch}
            onChange={(event) => setSearch(event.target.value)}
            placeholder="Search assets"
            aria-label="Search assets"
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
              {runningStep?.meta ?? runningStep?.label ?? "Working..."}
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
          <span className="block truncate text-body font-medium text-fg">Approval required</span>
        );
      case "done":
        return (
          <button
            type="button"
            onClick={openTrace}
            className="flex w-full min-w-0 items-center gap-2 text-left"
          >
            <span className="text-body font-medium text-fg">Done.</span>
            {selectedTrace?.meta ? (
              <span className="truncate text-caption text-fg-subtle">{selectedTrace.meta}</span>
            ) : null}
          </button>
        );
      case "prompt":
        return (
          <div className="flex w-full min-w-0 items-center gap-1.5 overflow-hidden">
            <ChipRow items={chipItems} />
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
              placeholder={phase === "done" ? "Follow up... (/ or @)" : "Ask Agent... (/ or @)"}
              aria-label={phase === "done" ? "Follow up input" : "Ask Agent"}
              aria-expanded={Boolean(trigger.kind)}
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
      case "clear":
        return (
          <button
            type="button"
            onClick={() => setSearch("")}
            aria-label="Clear search"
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
            aria-label="Stop agent run"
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
            aria-label={expanded ? "Collapse" : "Expand trace"}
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
            aria-label="Send"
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
          <IslandPicker
            label="Mode"
            empty="No matching modes."
            activeIndex={pickIndex}
            onHover={setPickIndex}
            onPick={pickMode}
            items={filteredModes.map((item) => ({
              id: item.id,
              title: `/${item.id}`,
              subtitle: item.description,
              selected: mode === item.id,
              trailing:
                mode === item.id ? <Check className="size-4 shrink-0 text-accent-text" /> : null,
            }))}
          />
        );
      case "mention":
        return (
          <IslandPicker
            label="Mention"
            empty="No matching entities."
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
                    {item.kind}
                    {active ? <Check className="size-3.5 text-accent-text" /> : null}
                  </span>
                ),
              };
            })}
          />
        );
      case "approval":
        return approvalBlock.approval ? (
          <ApprovalView block={approvalBlock} onApprove={onApprove} />
        ) : null;
      case "trace":
        return (
          <TraceStage
            blocks={blocks}
            selectedId={selectedTrace?.id ?? null}
            view={traceView}
            onSelect={selectTrace}
            onViewChange={setTraceView}
          />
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
      <BorderGlow mode={glowMode} glowRef={glowRef} geometry={rimGeometry} />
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
        <form onSubmit={handleSubmit} className="flex h-[34px] shrink-0 items-center gap-2 px-1">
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
      <div ref={rootRef} style={rootStyle} className={cx("w-full max-w-md", className)}>
        {shell}
      </div>
    );
  }

  return (
    <div ref={rootRef} style={rootStyle} className={cx("relative h-9 w-full max-w-md", className)}>
      <div className="absolute inset-x-0 top-0 z-dropdown">{shell}</div>
    </div>
  );
}

// ---------------------------------------------------------------------------

interface ChipItem {
  key: string;
  label: string;
  strong: boolean;
  onRemove: () => void;
}

/** Mode and mention chips: each one unfolds into the row and folds back out of it. */
function ChipRow({ items }: { items: ChipItem[] }) {
  const [present, remove] = usePresenceList(items, (item) => item.key);
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
  }, []);
  return (
    <>
      {present.map(({ item, key, leaving }) => (
        <Chip
          key={key}
          leaving={leaving}
          animateIn={mounted.current}
          strong={item.strong}
          onClick={item.onRemove}
          onExited={() => remove(key)}
        >
          {item.label}
        </Chip>
      ))}
    </>
  );
}

const CHIP_GAP = 6;

function Chip({
  leaving,
  animateIn,
  strong,
  onClick,
  onExited,
  children,
}: {
  leaving: boolean;
  animateIn: boolean;
  strong: boolean;
  onClick: () => void;
  onExited: () => void;
  children: ReactNode;
}) {
  const ref = useRef<HTMLButtonElement>(null);
  const first = useRef(true);
  const exitedRef = useRef(onExited);
  exitedRef.current = onExited;

  useLayoutEffect(() => {
    const el = ref.current;
    const isFirst = first.current;
    first.current = false;
    if (!el || prefersReducedMotion()) {
      if (leaving) exitedRef.current();
      return;
    }
    const folded = {
      marginInlineEnd: `${-(el.offsetWidth + CHIP_GAP)}px`,
      opacity: 0,
      transform: "scale(0.6)",
      filter: "blur(4px)",
    };
    const open = { marginInlineEnd: "0px", opacity: 1, transform: "scale(1)", filter: "blur(0px)" };
    for (const animation of el.getAnimations()) animation.cancel();
    if (leaving) {
      const animation = el.animate([open, folded], {
        duration: 180,
        easing: EXIT_EASING,
        fill: "both",
      });
      animation.finished.then(
        () => exitedRef.current(),
        () => {},
      );
      return;
    }
    if (isFirst && !animateIn) return;
    const { easing, duration } = bake(springs.content);
    const animation = el.animate([folded, open], { duration, easing, fill: "both" });
    animation.finished.then(
      () => animation.cancel(),
      () => {},
    );
    // Runs once on mount and once when the chip starts leaving.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [leaving]);

  return (
    <button
      ref={ref}
      type="button"
      onClick={onClick}
      inert={leaving || undefined}
      className={cx(
        "inline-flex h-6 shrink-0 origin-left items-center gap-1 rounded-full border bg-bg-sunken px-2 text-caption",
        "transition-[background-color,border-color] duration-fast ease-enter hover:bg-hover",
        strong ? "border-border-strong font-medium text-fg" : "border-border text-fg",
      )}
    >
      <span className="max-w-20 truncate">{children}</span>
      <X className="size-3 text-fg-subtle" />
    </button>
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
  const ref = useRef<HTMLDivElement>(null);
  useStaggerIn(ref, block.id, { from: { opacity: 0, y: 8, blur: 5 }, step: 45, delay: 90 });
  if (!block.approval) return null;
  return (
    <div ref={ref} className="flex min-h-0 flex-1 flex-col justify-between p-4">
      <div className="space-y-1.5 overflow-y-auto overscroll-contain">
        <span data-stagger className="block text-label text-warning">
          Approve?
        </span>
        <p data-stagger className="text-title text-fg">
          {block.approval.title}
        </p>
        <p data-stagger className="text-body text-fg-muted">
          {block.approval.detail}
        </p>
      </div>
      <div data-stagger className="flex items-center justify-end gap-2 pt-2">
        <Button size="sm" variant="outline" onClick={() => onApprove?.(block.id, false)}>
          Cancel
        </Button>
        <Button size="sm" variant="ink" onClick={() => onApprove?.(block.id, true)}>
          {block.approval.confirmLabel}
        </Button>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------------------

/** Rim-light speed along the border, px/s: the same on straight edges and round ends. */
const RUN_SPEED = 390;
const WAIT_SPEED = 150;
/** A snake's body as a share of the rim. */
const SNAKE_SHARE = 0.36;
/** Room around the shell for the halo, px. */
const GLOW_PAD = 14;
/** The rim band: the 1px border plus 1px outside it, as the light reads best. */
const BAND = 2;
const GLOW_IN_MS = 420;
const GLOW_OUT_MS = 1000;
/** Sine in-out: the light holds a beat while it slows, then dims; a fade, not a switch. */
const GLOW_OUT_EASING = "cubic-bezier(0.37, 0, 0.63, 1)";

interface RimGeometry {
  width: number;
  height: number;
  radius: number;
}

function perimeterOf({ width, height, radius }: RimGeometry): number {
  const r = Math.min(radius, width / 2, height / 2);
  return 2 * (width - 2 * r) + 2 * (height - 2 * r) + 2 * Math.PI * r;
}

/**
 * The point `fraction` of the way round a centred rounded rectangle,
 * clockwise from the middle of its top edge.
 */
function pointOnRim(fraction: number, { width, height, radius }: RimGeometry): [number, number] {
  const r = Math.min(radius, width / 2, height / 2);
  const hw = width / 2;
  const hh = height / 2;
  const straightX = hw - r;
  const straightY = hh - r;
  const arc = (Math.PI * r) / 2;
  let s = (((fraction % 1) + 1) % 1) * perimeterOf({ width, height, radius: r });
  const corner = (cx: number, cy: number, from: number): [number, number] => {
    const a = from + (s / Math.max(arc, 1e-6)) * (Math.PI / 2);
    return [cx + r * Math.cos(a), cy + r * Math.sin(a)];
  };
  // Each leg: consume its length or land on it.
  if (s <= straightX) return [s, -hh];
  s -= straightX;
  if (s <= arc) return corner(straightX, -straightY, -Math.PI / 2);
  s -= arc;
  if (s <= 2 * straightY) return [hw, -straightY + s];
  s -= 2 * straightY;
  if (s <= arc) return corner(straightX, straightY, 0);
  s -= arc;
  if (s <= 2 * straightX) return [straightX - s, hh];
  s -= 2 * straightX;
  if (s <= arc) return corner(-straightX, straightY, Math.PI / 2);
  s -= arc;
  if (s <= 2 * straightY) return [-hw, straightY - s];
  s -= 2 * straightY;
  if (s <= arc) return corner(-straightX, -straightY, Math.PI);
  s -= arc;
  return [-straightX + s, -hh];
}

interface RimColors {
  accent: string;
  warning: string;
  base: string;
}

function readColors(el: Element): RimColors {
  const style = getComputedStyle(el);
  return {
    accent: style.getPropertyValue("--lm-accent").trim(),
    warning: style.getPropertyValue("--lm-warning").trim(),
    base: style.getPropertyValue("--lm-border-strong").trim(),
  };
}

/**
 * Strokes one snake: `length` px of rim ending at `head`, drawn as short
 * slices so its brightness can fall off along the body. `profile` maps the
 * position along the body (0 tail, 1 head) to alpha.
 */
function strokeSnake(
  ctx: CanvasRenderingContext2D,
  rim: RimGeometry,
  head: number,
  length: number,
  profile: (t: number) => number,
  sliceLength = 2,
): void {
  const perimeter = perimeterOf(rim);
  const slices = Math.max(6, Math.ceil(length / sliceLength));
  const step = length / slices / perimeter;
  let [px, py] = pointOnRim(head - length / perimeter, rim);
  for (let i = 1; i <= slices; i += 1) {
    const [x, y] = pointOnRim(head - length / perimeter + i * step, rim);
    const alpha = profile((i - 0.5) / slices);
    if (alpha > 0.004) {
      ctx.globalAlpha = alpha;
      ctx.beginPath();
      ctx.moveTo(px, py);
      ctx.lineTo(x, y);
      ctx.stroke();
    }
    px = x;
    py = y;
  }
  ctx.globalAlpha = 1;
}

/**
 * The rim light, a snake running round the border at a constant speed with a
 * constant length: head and tail travel the straight edges and the rounded
 * ends alike (a spun conic gradient races along a wide pill's long edges and
 * crawls round its ends, and its tail stretches and squeezes with the angle).
 *
 * It is painted on a canvas behind the surface, whose border turns
 * transparent while lit, so the light is a 2px band of the rim with its halo
 * outside. Every frame samples the rim path, so the snake follows the shell
 * as it springs open.
 *
 * Leaving, the snake keeps moving while it slows and dims over a long ease,
 * so a finished run comes to rest instead of switching off.
 */
function BorderGlow({
  mode,
  glowRef,
  geometry,
}: {
  mode: "off" | "run" | "wait";
  glowRef: RefObject<HTMLDivElement | null>;
  geometry: RefObject<RimGeometry>;
}) {
  const [drawn, setDrawn] = useState(mode);
  if (mode !== "off" && drawn !== mode) setDrawn(mode);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const haloRef = useRef<HTMLCanvasElement>(null);
  const rate = useRef(1);
  const fade = useRef<Animation | null>(null);
  const decel = useRef<number | null>(null);

  useEffect(() => {
    const canvas = canvasRef.current;
    const halo = haloRef.current;
    const ctx = canvas?.getContext("2d");
    const haloCtx = halo?.getContext("2d");
    if (!canvas || !halo || !ctx || !haloCtx || drawn === "off") return;
    const running = drawn === "run";
    const speed = running ? RUN_SPEED : WAIT_SPEED;
    const reduced = prefersReducedMotion();
    let colors = readColors(canvas);
    let fraction = 0;
    let elapsed = 0;
    let last = performance.now();
    let frame = 0;
    let frames = 0;

    // Sizes a canvas to its box at device resolution and centres the rim in it.
    const prepare = (
      el: HTMLCanvasElement,
      c: CanvasRenderingContext2D,
      rim: RimGeometry,
      dpr: number,
    ) => {
      const w = el.clientWidth;
      const h = el.clientHeight;
      if (el.width !== Math.round(w * dpr)) el.width = Math.round(w * dpr);
      if (el.height !== Math.round(h * dpr)) el.height = Math.round(h * dpr);
      c.setTransform(dpr, 0, 0, dpr, 0, 0);
      c.clearRect(0, 0, w, h);
      c.translate(GLOW_PAD + rim.width / 2, GLOW_PAD + rim.height / 2);
      c.lineCap = "butt";
    };

    const paint = (now: number) => {
      const dt = Math.min(0.064, (now - last) / 1000);
      last = now;
      elapsed += dt;
      // Cheap enough to follow a theme switch within a few frames.
      if (++frames % 20 === 0) colors = readColors(canvas);

      const rim = geometry.current;
      const perimeter = Math.max(perimeterOf(rim), 1);
      if (!reduced) fraction += (dt * speed * rate.current) / perimeter;

      prepare(canvas, ctx, rim, window.devicePixelRatio || 1);
      // The halo is blurred anyway; a quarter of the pixels is plenty.
      prepare(halo, haloCtx, rim, 1);

      // The band itself, standing in for the border that stepped aside.
      ctx.lineWidth = BAND;
      ctx.strokeStyle = colors.base;
      ctx.beginPath();
      ctx.roundRect(-rim.width / 2, -rim.height / 2, rim.width, rim.height, rim.radius);
      ctx.stroke();

      // The halo is a wide, faint copy that CSS blurs on the compositor.
      haloCtx.lineWidth = 6;
      // One snake while running, two (half a lap apart) while an approval
      // waits: the same streamlined body, swelling in the middle and fading
      // at both ends. Only the wait breathes.
      const breath = running ? 1 : 0.45 + 0.55 * (0.5 - 0.5 * Math.cos((elapsed * Math.PI) / 1.3));
      const length = perimeter * SNAKE_SHARE;
      const body = (t: number) => breath * Math.sin(Math.PI * t) ** 1.4;
      const color = running ? colors.accent : colors.warning;
      ctx.strokeStyle = color;
      haloCtx.strokeStyle = color;
      ctx.lineWidth = BAND;
      for (const offset of running ? [0] : [0, 0.5]) {
        strokeSnake(haloCtx, rim, fraction + offset, length, (t) => 0.45 * body(t), 6);
        strokeSnake(ctx, rim, fraction + offset, length, body);
      }
      frame = requestAnimationFrame(paint);
    };
    frame = requestAnimationFrame(paint);
    return () => cancelAnimationFrame(frame);
  }, [drawn, geometry]);

  // Fading in and out, from wherever the last fade left off.
  useEffect(() => {
    const root = glowRef.current;
    if (!root) return;
    const current = Number(getComputedStyle(root).opacity);
    fade.current?.cancel();
    if (decel.current !== null) cancelAnimationFrame(decel.current);
    decel.current = null;

    if (mode !== "off") {
      rate.current = 1;
      fade.current = root.animate([{ opacity: current }, { opacity: 1 }], {
        duration: GLOW_IN_MS * (1 - current),
        easing: "cubic-bezier(0.2, 0, 0, 1)",
        fill: "forwards",
      });
      return;
    }
    if (drawn === "off") return;

    const animation = root.animate([{ opacity: current }, { opacity: 0 }], {
      duration: prefersReducedMotion() ? 120 : GLOW_OUT_MS,
      easing: GLOW_OUT_EASING,
      fill: "forwards",
    });
    fade.current = animation;
    const start = performance.now();
    const slow = (now: number) => {
      const t = Math.min(1, (now - start) / GLOW_OUT_MS);
      // Ease the snake's speed down to a quarter as it dims.
      rate.current = 1 - 0.75 * (1 - (1 - t) * (1 - t));
      decel.current = t < 1 ? requestAnimationFrame(slow) : null;
    };
    decel.current = requestAnimationFrame(slow);
    animation.finished.then(
      () => setDrawn("off"),
      () => {},
    );
    // Only a change of `mode` starts or reverses a fade.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mode]);

  useEffect(
    () => () => {
      if (decel.current !== null) cancelAnimationFrame(decel.current);
    },
    [],
  );

  return (
    <div
      ref={glowRef}
      aria-hidden
      className="pointer-events-none absolute"
      style={{
        opacity: 0,
        left: -GLOW_PAD,
        top: -GLOW_PAD,
        width: `calc(100% + ${GLOW_PAD * 2}px)`,
        // Follows the shell, so the canvases hold no more pixels than the rim needs.
        height: `calc(100% + ${GLOW_PAD * 2}px)`,
      }}
    >
      {drawn !== "off" ? (
        <>
          <canvas ref={haloRef} className="absolute inset-0 size-full blur-[5px]" />
          <canvas ref={canvasRef} className="absolute inset-0 size-full" />
        </>
      ) : null}
    </div>
  );
}
