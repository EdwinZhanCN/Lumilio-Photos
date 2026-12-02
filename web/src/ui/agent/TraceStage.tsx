import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { Layers, PanelRightOpen } from "lucide-react";
import { cx } from "../cx";
import { Badge } from "../display";
import {
  EXIT_EASING,
  REST,
  Swap,
  animatePose,
  bake,
  clamp,
  prefersReducedMotion,
  rubberBand,
  rubberBandInverse,
  springs,
  useSpring,
} from "../spring";
import { traceIcon, traceIconKey, type IslandTraceBlock, type TraceView } from "./model";
import { useAgentStrings } from "./strings";

/** Damped pull, in px, past which letting go collapses the card into the list. */
const TRIGGER_PX = 34;
/** The rubber band's reach (UIScrollView uses the viewport; a shorter band reads tighter). */
const BAND = 140;
/** Raw wheel travel that commits without waiting for the wheel to go quiet. */
const WHEEL_COMMIT_RAW = 170;
const WHEEL_IDLE_MS = 140;
const RING_RADIUS = 6;
const RING_CIRCUMFERENCE = 2 * Math.PI * RING_RADIUS;
/** Tracks the wheel closely but filters a notched mouse wheel's steps. */
const FOLLOW = { response: 0.12, dampingFraction: 1 };

/** d(rubberBand)/d(offset): how much damped travel one px of finger buys at `raw`. */
function bandSlope(raw: number): number {
  const k = (raw * 0.55) / BAND + 1;
  return 0.55 / (k * k);
}

export interface TraceStageProps {
  blocks: IslandTraceBlock[];
  selectedId: string | null;
  view: TraceView;
  onSelect: (id: string) => void;
  onViewChange: (view: TraceView) => void;
  /** Draws a step's body; plain text when absent. */
  renderBody?: (block: IslandTraceBlock) => ReactNode;
  /** Offers to continue in the full assistant surface. */
  onOpenFull?: () => void;
}

/**
 * The trace inside the expanded island: one card (`detail`) or a scrollable
 * list of pills (`list`). The card and the selected pill are the same object
 * in two sizes — collapsing shrinks the card into its pill while the others
 * ripple in around it; opening a pill grows it back into the card.
 *
 * Pulling past either edge of the card stretches it on an iOS rubber band; a
 * cue fills as it goes and flips to "Release" at the threshold. Letting go
 * early springs back with the finger's own velocity.
 */
export function TraceStage({
  blocks,
  selectedId,
  view,
  onSelect,
  onViewChange,
  renderBody,
  onOpenFull,
}: TraceStageProps) {
  const strings = useAgentStrings();
  const stageRef = useRef<HTMLDivElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const cardRef = useRef<HTMLDivElement>(null);
  const detailRef = useRef<HTMLDivElement>(null);
  const scrollRef = useRef<HTMLDivElement>(null);
  const contentRef = useRef<HTMLDivElement>(null);
  const cueRef = useRef<HTMLDivElement>(null);
  const cueChipRef = useRef<HTMLSpanElement>(null);
  const ringRef = useRef<SVGCircleElement>(null);

  const selected = blocks.find((b) => b.id === selectedId) ?? blocks[blocks.length - 1] ?? null;
  const selectedIndex = selected ? blocks.indexOf(selected) : -1;
  const canCollapse = blocks.length > 1;

  // ---- pull-to-collapse ---------------------------------------------------
  const [ready, setReady] = useState(false);
  const readyRef = useRef(false);
  const pullDir = useRef<0 | 1 | -1>(0);
  const raw = useRef(0);

  const pull = useSpring(
    0,
    springs.release,
    (value) => {
      const scroll = scrollRef.current;
      const content = contentRef.current;
      const cue = cueRef.current;
      const ring = ringRef.current;
      const dir = pullDir.current || 1;
      const progress = clamp(value / TRIGGER_PX, 0, 1.4);
      if (scroll) {
        scroll.style.transform = value > 0.05 ? `translate3d(0, ${dir * value}px, 0)` : "";
      }
      if (content) {
        const p = Math.min(progress, 1);
        content.style.transformOrigin = dir === 1 ? "50% 100%" : "50% 0%";
        content.style.transform = value > 0.05 ? `scale(${1 - 0.035 * p})` : "";
        content.style.opacity = value > 0.05 ? String(1 - 0.28 * p) : "";
      }
      if (cue) {
        const p = Math.min(progress, 1);
        cue.style.top = dir === 1 ? "0px" : "auto";
        cue.style.bottom = dir === -1 ? "0px" : "auto";
        cue.style.opacity = String(clamp((p - 0.06) * 1.7, 0, 1));
        cue.style.transform = `translate3d(0, ${dir * (-10 + 10 * p)}px, 0)`;
      }
      if (ring)
        ring.style.strokeDashoffset = String(RING_CIRCUMFERENCE * (1 - Math.min(progress, 1)));
    },
    0.05,
  );

  const cueScale = useSpring(
    1,
    springs.wobble,
    (value) => {
      const chip = cueChipRef.current;
      if (chip) chip.style.transform = `scale(${value})`;
    },
    0.0005,
  );

  const setReadyState = (next: boolean, haptic: boolean) => {
    if (readyRef.current === next) return;
    readyRef.current = next;
    setReady(next);
    if (next) {
      cueScale.impulse(1.1, springs.wobble);
      if (haptic) navigator.vibrate?.(8);
    } else {
      cueScale.impulse(-0.5, springs.wobble);
    }
  };

  const onViewChangeRef = useRef(onViewChange);
  onViewChangeRef.current = onViewChange;

  const pullEnabled = view === "detail" && canCollapse;

  useEffect(() => {
    if (!pullEnabled) return;
    const el = scrollRef.current;
    if (!el) return;

    let idleTimer: number | null = null;
    let lastWheelAt = 0;
    let momentumLock = false;
    let touchStartY: number | null = null;
    let touchLock: 0 | 1 | -1 = 0;
    let carried = 0;
    let lastY = 0;
    let lastT = 0;
    let velocity = 0;

    const clearIdle = () => {
      if (idleTimer !== null) window.clearTimeout(idleTimer);
      idleTimer = null;
    };

    const finish = () => {
      raw.current = 0;
      const unsubscribe = pull.onRest(() => {
        unsubscribe();
        if (raw.current === 0) pullDir.current = 0;
      });
    };

    const release = (fingerVelocity = 0) => {
      clearIdle();
      setReadyState(false, false);
      const damped = fingerVelocity * bandSlope(raw.current);
      finish();
      pull.set(0, { config: springs.release, velocity: damped });
    };

    const commit = () => {
      clearIdle();
      setReadyState(false, false);
      finish();
      pull.set(0, { config: springs.settle });
      onViewChangeRef.current("list");
    };

    const atEdges = () => ({
      top: el.scrollTop <= 1,
      bottom: el.scrollTop + el.clientHeight >= el.scrollHeight - 1,
    });

    const onWheel = (event: WheelEvent) => {
      const now = performance.now();
      const gap = now - lastWheelAt;
      lastWheelAt = now;
      if (momentumLock && gap > 120) momentumLock = false;

      const dy = event.deltaMode === 1 ? event.deltaY * 16 : event.deltaY;
      const edges = atEdges();
      const active = pullDir.current !== 0 && raw.current > 0;

      if (!active) {
        const dir: 0 | 1 | -1 = edges.top && dy < 0 ? 1 : edges.bottom && dy > 0 ? -1 : 0;
        if (dir === 0) return;
        // Inertia from a swipe that already resolved must not start a new pull.
        if (momentumLock) {
          event.preventDefault();
          return;
        }
        pullDir.current = dir;
      }

      event.preventDefault();
      const delta = pullDir.current === 1 ? -dy : dy;
      raw.current = Math.max(0, raw.current + clamp(delta, -48, 40));
      if (raw.current === 0) {
        release();
        return;
      }
      const damped = rubberBand(raw.current, BAND);
      pull.set(damped, { config: FOLLOW });
      setReadyState(damped >= TRIGGER_PX, false);

      clearIdle();
      if (raw.current >= WHEEL_COMMIT_RAW) {
        momentumLock = true;
        commit();
        return;
      }
      idleTimer = window.setTimeout(() => {
        momentumLock = true;
        if (rubberBand(raw.current, BAND) >= TRIGGER_PX) commit();
        else release();
      }, WHEEL_IDLE_MS);
    };

    const onTouchStart = (event: TouchEvent) => {
      const y = event.touches[0]?.clientY;
      if (y === undefined) return;
      touchStartY = y;
      lastY = y;
      lastT = performance.now();
      velocity = 0;
      touchLock = 0;
      carried = 0;
      // Catch a band that is still springing back and keep pulling from there.
      if (pullDir.current !== 0 && pull.value > 0.5) {
        pull.stop();
        carried = rubberBandInverse(pull.value, BAND);
        touchLock = pullDir.current;
      }
    };

    const onTouchMove = (event: TouchEvent) => {
      const y = event.touches[0]?.clientY;
      if (touchStartY === null || y === undefined) return;
      const now = performance.now();
      const dt = Math.max(1, now - lastT);
      const instant = ((y - lastY) / dt) * 1000;
      velocity = velocity * 0.6 + instant * 0.4;
      lastY = y;
      lastT = now;

      const delta = y - touchStartY;
      if (touchLock === 0) {
        const edges = atEdges();
        if (edges.top && delta > 4) touchLock = 1;
        else if (edges.bottom && delta < -4) touchLock = -1;
        else return;
        pullDir.current = touchLock;
        touchStartY = y - touchLock * 4;
      }
      const travel = Math.max(0, touchLock * (y - touchStartY) + carried);
      event.preventDefault();
      raw.current = travel;
      const damped = rubberBand(travel, BAND);
      pull.jump(damped);
      setReadyState(damped >= TRIGGER_PX, true);
    };

    const onTouchEnd = () => {
      if (touchStartY === null) return;
      touchStartY = null;
      if (touchLock === 0) return;
      const lock = touchLock;
      touchLock = 0;
      if (rubberBand(raw.current, BAND) >= TRIGGER_PX) commit();
      else release(lock * velocity);
    };

    el.addEventListener("wheel", onWheel, { passive: false });
    el.addEventListener("touchstart", onTouchStart, { passive: true });
    el.addEventListener("touchmove", onTouchMove, { passive: false });
    el.addEventListener("touchend", onTouchEnd, { passive: true });
    el.addEventListener("touchcancel", onTouchEnd, { passive: true });
    return () => {
      clearIdle();
      el.removeEventListener("wheel", onWheel);
      el.removeEventListener("touchstart", onTouchStart);
      el.removeEventListener("touchmove", onTouchMove);
      el.removeEventListener("touchend", onTouchEnd);
      el.removeEventListener("touchcancel", onTouchEnd);
    };
    // `pull`, `cueScale` and the ref'd callback are stable for the component's life.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pullEnabled]);

  // ---- the card <-> pill morph --------------------------------------------
  const lastView = useRef(view);
  const knownIds = useRef<Set<string> | null>(null);

  useLayoutEffect(() => {
    const from = lastView.current;
    lastView.current = view;
    if (from === view) return;
    const stage = stageRef.current;
    const list = listRef.current;
    const card = cardRef.current;
    const detail = detailRef.current;
    if (!stage || !list || !card || !detail || !selected) return;

    const pills = Array.from(list.querySelectorAll<HTMLElement>("[data-trace-id]"));
    const pill = pills.find((node) => node.dataset.traceId === selected.id);
    if (!pill) return;

    if (view === "list") {
      // Bring the landing pill into view before measuring where it is.
      const centred = pill.offsetTop - (list.clientHeight - pill.offsetHeight) / 2;
      list.scrollTop = clamp(centred, 0, list.scrollHeight - list.clientHeight);
    }

    const s = stage.getBoundingClientRect();
    const p = pill.getBoundingClientRect();
    const reduced = prefersReducedMotion();
    const shared = bake(springs.shared);
    const pillCenterX = p.left - s.left + p.width / 2;
    const pillCenterY = p.top - s.top + p.height / 2;
    const drift = (pillCenterY - s.height / 2) * 0.22;
    detail.style.transformOrigin = `${pillCenterX}px ${pillCenterY}px`;

    const pillStyle = getComputedStyle(pill);
    const raised = getComputedStyle(stage).getPropertyValue("--lm-bg-raised").trim();
    const cardFull = {
      top: "0px",
      left: "0px",
      width: `${s.width}px`,
      height: `${s.height}px`,
      borderRadius: "0px",
      backgroundColor: raised,
      borderColor: "transparent",
    };
    const cardPill = {
      top: `${p.top - s.top}px`,
      left: `${p.left - s.left}px`,
      width: `${p.width}px`,
      height: `${p.height}px`,
      borderRadius: `${p.height / 2}px`,
      backgroundColor: pillStyle.backgroundColor,
      borderColor: pillStyle.borderTopColor,
    };

    // The card exists only while morphing; at rest the shell's own surface is
    // the card, so it must leave no inline style behind (a committed frame
    // would either hide it for good or leave it painting over the rim).
    const morphCard = (from: Keyframe, to: Keyframe): Animation[] => {
      const midFlight = card.getAnimations().length > 0;
      let start: Keyframe = { ...from, opacity: 1 };
      if (midFlight) {
        const live = getComputedStyle(card);
        start = {
          top: live.top,
          left: live.left,
          width: live.width,
          height: live.height,
          borderRadius: live.borderRadius,
          backgroundColor: live.backgroundColor,
          borderColor: live.borderTopColor,
          opacity: 1,
        };
      }
      for (const animation of card.getAnimations()) animation.cancel();
      card.removeAttribute("style");
      return [
        card.animate([start, { ...to, opacity: 1 }], {
          duration: shared.duration,
          easing: shared.easing,
          fill: "both",
        }),
      ];
    };
    const settle = (animations: Animation[]) => {
      Promise.all(animations.map((a) => a.finished)).then(
        () => {
          animations.forEach((a) => a.cancel());
          card.removeAttribute("style");
        },
        () => {},
      );
    };

    if (view === "list") {
      // Card shrinks into its pill; the text leaves first, toward the pill.
      animatePose(
        detail,
        null,
        { opacity: 0, scale: 0.9, y: drift, blur: 5 },
        { duration: 170, easing: EXIT_EASING },
      );
      if (!reduced) {
        const morph = morphCard(cardFull, cardPill);
        const handoff = card.animate([{ opacity: 1 }, { opacity: 0 }], {
          delay: shared.duration * 0.36,
          duration: 150,
          easing: "linear",
          fill: "both",
        });
        settle([...morph, handoff]);
      }
      // The others ripple in outward from the landing pill, converging on it.
      pills.forEach((node, index) => {
        if (node === pill) {
          animatePose(node, { opacity: 0 }, REST, {
            duration: 160,
            delay: reduced ? 0 : shared.duration * 0.3,
            easing: "linear",
          });
          return;
        }
        const distance = Math.abs(index - selectedIndex);
        const away = Math.sign(index - selectedIndex);
        animatePose(node, { opacity: 0, y: away * 12, scale: 0.97, blur: 4 }, REST, {
          spring: springs.content,
          delay: 70 + distance * 36,
        });
      });
      return;
    }

    // list -> detail: the pill grows into the card; the rest step back.
    pills.forEach((node, index) => {
      if (node === pill) {
        animatePose(node, null, { opacity: 0 }, { duration: 60, easing: "linear" });
        return;
      }
      const distance = Math.abs(index - selectedIndex);
      const away = Math.sign(index - selectedIndex);
      animatePose(
        node,
        null,
        { opacity: 0, y: away * 6, scale: 0.97, blur: 3 },
        { duration: 150, easing: EXIT_EASING, delay: distance * 14 },
      );
    });
    if (!reduced) {
      settle(morphCard(cardPill, cardFull));
    }
    animatePose(detail, { opacity: 0, scale: 0.92, y: drift, blur: 8 }, REST, {
      spring: springs.content,
      delay: reduced ? 0 : shared.duration * 0.14,
    });
  }, [view, selected, selectedIndex]);

  // New pills (a run still streaming) settle in rather than appear.
  useLayoutEffect(() => {
    const list = listRef.current;
    const ids = new Set(blocks.map((b) => b.id));
    const known = knownIds.current;
    knownIds.current = ids;
    if (!known || !list || view !== "list") return;
    for (const node of list.querySelectorAll<HTMLElement>("[data-trace-id]")) {
      if (!known.has(node.dataset.traceId ?? "")) {
        animatePose(node, { opacity: 0, y: 10, scale: 0.97, blur: 4 }, REST, {
          spring: springs.content,
        });
      }
    }
  }, [blocks, view]);

  // ---- detail swaps: only animate when the card is already showing ---------
  const shownIndex = useRef(selectedIndex);
  const detailWasShown = useRef(view === "detail");
  const detailDirection = selectedIndex >= shownIndex.current ? 1 : -1;
  const detailInstant = view !== "detail" || !detailWasShown.current;
  useEffect(() => {
    shownIndex.current = selectedIndex;
    detailWasShown.current = view === "detail";
  });

  return (
    <div ref={stageRef} className="relative min-h-0 flex-1 overflow-hidden">
      {/* The list of pills, under everything. */}
      <div
        ref={listRef}
        inert={view !== "list" || undefined}
        aria-hidden={view !== "list" || undefined}
        className="absolute inset-0 flex flex-col gap-1.5 overflow-y-auto overscroll-contain p-3"
      >
        {blocks.map((item) => {
          const isCurrent = item.id === selected?.id;
          return (
            <button
              key={item.id}
              type="button"
              data-trace-id={item.id}
              onClick={() => {
                onSelect(item.id);
                onViewChange("detail");
              }}
              className={cx(
                "flex h-9 shrink-0 items-center gap-2 rounded-full border px-3 text-left",
                "transition-[background-color,border-color,scale] duration-(--island-spring-duration) ease-(--island-spring) active:scale-[0.97]",
                isCurrent
                  ? "border-accent bg-accent-soft"
                  : "border-border bg-bg-sunken hover:border-border-strong hover:bg-hover",
              )}
            >
              <Swap
                swapKey={traceIconKey(item, isCurrent)}
                variant="icon"
                className="size-4 shrink-0 place-items-center"
                itemClassName="grid place-items-center"
              >
                {traceIcon(item, isCurrent)}
              </Swap>
              <span
                className={cx(
                  "min-w-0 flex-1 truncate text-body font-medium transition-colors duration-base ease-enter",
                  isCurrent ? "text-accent-text" : "text-fg",
                )}
              >
                {item.label}
              </span>
              {item.meta ? (
                <span className="shrink-0 text-caption text-fg-subtle tabular-nums">
                  {item.meta}
                </span>
              ) : null}
            </button>
          );
        })}
      </div>

      {/* The card: the one surface that is a pill in the list and the whole stage in detail. */}
      <div
        ref={cardRef}
        aria-hidden
        className={cx(
          "pointer-events-none absolute inset-0 border border-transparent bg-bg-raised",
          view !== "detail" && "opacity-0",
        )}
      />

      {/* The card's content. */}
      <div
        ref={detailRef}
        inert={view !== "detail" || undefined}
        aria-hidden={view !== "detail" || undefined}
        className={cx("absolute inset-0 flex flex-col", view !== "detail" && "opacity-0")}
      >
        {canCollapse ? (
          <div
            ref={cueRef}
            aria-hidden
            className="pointer-events-none absolute inset-x-0 top-0 z-10 flex h-10 items-center justify-center opacity-0"
          >
            <span
              ref={cueChipRef}
              className={cx(
                "inline-flex h-7 items-center gap-1.5 rounded-full border px-2.5 text-caption font-medium",
                "transition-[background-color,border-color,color] duration-base ease-enter",
                ready
                  ? "border-accent bg-accent-soft text-accent-text"
                  : "border-border bg-bg-sunken text-fg-muted",
              )}
            >
              <svg className="size-3.5 -rotate-90" viewBox="0 0 16 16" fill="none">
                <circle
                  cx="8"
                  cy="8"
                  r={RING_RADIUS}
                  stroke="currentColor"
                  strokeOpacity="0.2"
                  strokeWidth="1.75"
                />
                <circle
                  ref={ringRef}
                  cx="8"
                  cy="8"
                  r={RING_RADIUS}
                  stroke="currentColor"
                  strokeWidth="1.75"
                  strokeLinecap="round"
                  strokeDasharray={RING_CIRCUMFERENCE}
                  strokeDashoffset={RING_CIRCUMFERENCE}
                />
              </svg>
              <span className="grid">
                <span className="invisible col-start-1 row-start-1">
                  {strings.releaseToCollapse}
                </span>
                <Swap
                  swapKey={ready ? "ready" : "pull"}
                  variant="roll"
                  direction={ready ? 1 : -1}
                  enterDelay={0}
                  className="col-start-1 row-start-1"
                >
                  {ready ? strings.releaseToCollapse : strings.pullToCollapse}
                </Swap>
              </span>
            </span>
          </div>
        ) : null}

        <div
          ref={scrollRef}
          className="flex min-h-0 flex-1 flex-col overflow-y-auto overscroll-contain p-3.5"
        >
          <div ref={contentRef}>
            {selected ? (
              <Swap
                swapKey={selected.id}
                variant="slot"
                direction={detailDirection}
                instant={detailInstant}
                className="items-start"
              >
                <TraceDetail
                  block={selected}
                  count={blocks.length}
                  canCollapse={canCollapse}
                  onCollapse={() => onViewChange("list")}
                  renderBody={renderBody}
                  onOpenFull={onOpenFull}
                />
              </Swap>
            ) : null}
          </div>
        </div>
      </div>
    </div>
  );
}

function TraceDetail({
  block,
  count,
  canCollapse,
  onCollapse,
  renderBody,
  onOpenFull,
}: {
  block: IslandTraceBlock;
  count: number;
  canCollapse: boolean;
  onCollapse: () => void;
  renderBody?: (block: IslandTraceBlock) => ReactNode;
  onOpenFull?: () => void;
}) {
  const strings = useAgentStrings();
  const chip = cx(
    "inline-flex shrink-0 items-center gap-1 rounded-full border border-border px-2 py-0.5 text-caption text-fg-subtle",
    "transition-[background-color,color,scale] duration-(--island-spring-duration) ease-(--island-spring) hover:bg-hover hover:text-fg active:scale-[0.94]",
  );
  return (
    <div>
      <div className="flex items-center justify-between gap-2 pb-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <Swap
            swapKey={traceIconKey(block)}
            variant="icon"
            className="size-4 shrink-0 place-items-center"
            itemClassName="grid place-items-center"
          >
            {traceIcon(block)}
          </Swap>
          <span className="truncate text-caption font-medium text-fg">{block.label}</span>
          {block.meta ? <Badge>{block.meta}</Badge> : null}
        </div>
        <div className="flex shrink-0 items-center gap-1">
          {canCollapse ? (
            <button
              type="button"
              onClick={onCollapse}
              aria-label={strings.showAllSteps}
              title={strings.showAllSteps}
              className={chip}
            >
              <Layers className="size-3" aria-hidden />
              <span className="tabular-nums">{count}</span>
            </button>
          ) : null}
          {onOpenFull ? (
            <button
              type="button"
              onClick={onOpenFull}
              aria-label={strings.openInPanel}
              title={strings.openInPanel}
              className={chip}
            >
              <PanelRightOpen className="size-3" aria-hidden />
            </button>
          ) : null}
        </div>
      </div>

      {renderBody ? (
        <div className="text-body text-fg">{renderBody(block)}</div>
      ) : (
        <p className="text-body whitespace-pre-line text-fg">{block.body}</p>
      )}

      {block.params && block.params.length > 0 ? (
        <dl className="mt-3 grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1 rounded-md border border-border bg-bg-sunken px-3 py-2 text-caption">
          {block.params.map((entry) => (
            <div key={entry.key} className="contents">
              <dt className="font-mono text-mono text-fg-subtle">{entry.key}</dt>
              <dd className="truncate font-mono text-mono text-fg">{entry.value}</dd>
            </div>
          ))}
        </dl>
      ) : null}
    </div>
  );
}
