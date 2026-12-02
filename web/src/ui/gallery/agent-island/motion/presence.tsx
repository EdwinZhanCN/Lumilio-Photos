import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
  type RefObject,
} from "react";
import { cx } from "../../..";
import { bake, prefersReducedMotion, springs, type SpringConfig } from "./spring";

/**
 * A pose is everything the island animates on an element besides layout:
 * one transform, one opacity, one blur. Blur is what makes swaps read as
 * light refocusing rather than boxes sliding.
 */
export interface Pose {
  opacity?: number;
  x?: number;
  y?: number;
  scale?: number;
  rotate?: number;
  blur?: number;
}

export const REST: Required<Pose> = { opacity: 1, x: 0, y: 0, scale: 1, rotate: 0, blur: 0 };

export const EXIT_EASING = "cubic-bezier(0.32, 0, 0.67, 0)";
export const OUT_EASING = "cubic-bezier(0.2, 0, 0, 1)";

export function poseKeyframe(pose: Pose): Keyframe {
  const p = { ...REST, ...pose };
  return {
    opacity: p.opacity,
    transform: `translate3d(${p.x}px, ${p.y}px, 0) scale(${p.scale}) rotate(${p.rotate}deg)`,
    filter: `blur(${p.blur}px)`,
  };
}

/**
 * Freezes whatever animations are running on `el` at their current frame so
 * the next animation starts from exactly where the element is now. This is
 * what makes every swap interruptible without a visible jump.
 */
export function freeze(el: Element): void {
  for (const animation of el.getAnimations()) {
    if (animation instanceof CSSTransition || animation instanceof CSSAnimation) continue;
    try {
      animation.commitStyles();
    } catch {
      // A detached or display:none element cannot commit; it has no frame to keep.
    }
    animation.cancel();
  }
}

interface AnimateOptions {
  spring?: SpringConfig;
  duration?: number;
  easing?: string;
  delay?: number;
}

function timing(options: AnimateOptions): { duration: number; easing: string; delay: number } {
  if (options.spring) {
    const baked = bake(options.spring);
    return { duration: baked.duration, easing: baked.easing, delay: options.delay ?? 0 };
  }
  return {
    duration: options.duration ?? 180,
    easing: options.easing ?? OUT_EASING,
    delay: options.delay ?? 0,
  };
}

function clearPoseStyles(el: HTMLElement): void {
  el.style.removeProperty("opacity");
  el.style.removeProperty("transform");
  el.style.removeProperty("filter");
}

/**
 * Animates `el` to `to`. With `from` it starts there; without, it starts from
 * the element's live, possibly mid-flight, pose. Animating to `REST` leaves no
 * inline styles behind once it lands.
 */
export function animatePose(
  el: HTMLElement,
  from: Pose | null,
  to: Pose,
  options: AnimateOptions,
): Animation {
  const reduced = prefersReducedMotion();
  const t = timing(options);
  if (reduced) {
    const fade = (pose: Pose | null): Pose | null => (pose ? { opacity: pose.opacity ?? 1 } : null);
    from = fade(from);
    to = { opacity: to.opacity ?? 1 };
    t.duration = Math.min(t.duration, 140);
    t.easing = "linear";
    t.delay = 0;
  }
  freeze(el);
  const frames = from ? [poseKeyframe(from), poseKeyframe(to)] : [poseKeyframe(to)];
  const animation = el.animate(frames, { ...t, fill: "both" });
  const settlesAtRest = Object.entries(to).every(
    ([key, value]) => REST[key as keyof Pose] === value,
  );
  animation.finished.then(
    () => {
      if (settlesAtRest) {
        animation.cancel();
        clearPoseStyles(el);
      }
    },
    () => {},
  );
  return animation;
}

// ---------------------------------------------------------------------------
// Swap: crossfades one keyed piece of UI into the next. The leaving piece is
// kept as a frozen snapshot of its last render, so it exits showing what it
// showed, not what the new state would make it show.

export type SwapVariant = "slot" | "icon" | "view" | "roll" | "launch";

interface VariantSpec {
  enter: (direction: number) => Pose;
  exit: (direction: number) => Pose;
  spring: SpringConfig;
  exitDuration: number;
}

const VARIANTS: Record<SwapVariant, VariantSpec> = {
  slot: {
    enter: (d) => ({ opacity: 0, y: 7 * d, scale: 0.97, blur: 4 }),
    exit: (d) => ({ opacity: 0, y: -6 * d, scale: 0.97, blur: 4 }),
    spring: springs.content,
    exitDuration: 150,
  },
  icon: {
    enter: (d) => ({ opacity: 0, scale: 0.35, rotate: -40 * d, blur: 3 }),
    exit: (d) => ({ opacity: 0, scale: 0.35, rotate: 40 * d, blur: 3 }),
    spring: springs.snappy,
    exitDuration: 130,
  },
  view: {
    enter: (d) => ({ opacity: 0, y: 10 * d, scale: 0.985, blur: 8 }),
    exit: () => ({ opacity: 0, y: -3, scale: 0.99, blur: 6 }),
    spring: springs.content,
    exitDuration: 140,
  },
  roll: {
    enter: (d) => ({ opacity: 0, y: 10 * d, blur: 3 }),
    exit: (d) => ({ opacity: 0, y: -10 * d, blur: 3 }),
    spring: springs.snappy,
    exitDuration: 160,
  },
  launch: {
    enter: (d) => ({ opacity: 0, y: 14 * d, scale: 0.6, blur: 2 }),
    exit: () => ({ opacity: 0, y: -16, scale: 0.7, blur: 2 }),
    spring: springs.snappy,
    exitDuration: 200,
  },
};

interface SwapEntry {
  key: string;
  node: ReactNode;
  /** The direction the content was travelling when it left. */
  direction: number;
}

export interface SwapProps {
  swapKey: string;
  children: ReactNode;
  variant?: SwapVariant;
  /** +1 enters from below (forward), -1 from above (backward). */
  direction?: number;
  /** A variant a given key leaves with instead of `variant` (the send arrow launches). */
  exitVariants?: Partial<Record<string, SwapVariant>>;
  /** Delay before the incoming piece starts, so the leaving one clears first. */
  enterDelay?: number;
  /** Replace without animating: something larger is already moving this content. */
  instant?: boolean;
  className?: string;
  itemClassName?: string;
}

export function Swap({
  swapKey,
  children,
  variant = "slot",
  direction = 1,
  exitVariants,
  enterDelay = 30,
  instant = false,
  className,
  itemClassName,
}: SwapProps) {
  const committed = useRef<SwapEntry>({ key: swapKey, node: children, direction });
  const [shownKey, setShownKey] = useState(swapKey);
  const [exiting, setExiting] = useState<SwapEntry[]>([]);
  const [hasMounted, setHasMounted] = useState(false);

  if (shownKey !== swapKey) {
    const leaving = { ...committed.current, direction };
    setShownKey(swapKey);
    setExiting((list) => [
      ...list.filter((entry) => entry.key !== swapKey && entry.key !== leaving.key),
      ...(instant ? [] : [leaving]),
    ]);
  }

  useLayoutEffect(() => {
    committed.current = { key: swapKey, node: children, direction };
  });
  useEffect(() => setHasMounted(true), []);

  const remove = useCallback(
    (key: string) => setExiting((list) => list.filter((entry) => entry.key !== key)),
    [],
  );

  return (
    <div className={cx("grid min-w-0 grid-cols-1 grid-rows-1", className)}>
      <SwapItem
        key={swapKey}
        leaving={false}
        animateIn={hasMounted && !instant}
        variant={variant}
        direction={direction}
        delay={enterDelay}
        className={itemClassName}
      >
        {children}
      </SwapItem>
      {exiting.map((entry) => (
        <SwapItem
          key={entry.key}
          leaving
          animateIn={false}
          variant={exitVariants?.[entry.key] ?? variant}
          direction={entry.direction}
          delay={0}
          className={itemClassName}
          onExited={() => remove(entry.key)}
        >
          {entry.node}
        </SwapItem>
      ))}
    </div>
  );
}

function SwapItem({
  leaving,
  animateIn,
  variant,
  direction,
  delay,
  className,
  onExited,
  children,
}: {
  leaving: boolean;
  animateIn: boolean;
  variant: SwapVariant;
  direction: number;
  delay: number;
  className?: string;
  onExited?: () => void;
  children: ReactNode;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const wasLeaving = useRef<boolean | null>(null);
  const exitedRef = useRef(onExited);
  exitedRef.current = onExited;

  useLayoutEffect(() => {
    const el = ref.current;
    const previous = wasLeaving.current;
    wasLeaving.current = leaving;
    if (!el) return;
    const spec = VARIANTS[variant];
    if (leaving) {
      const animation = animatePose(el, null, spec.exit(direction), {
        duration: spec.exitDuration,
        easing: EXIT_EASING,
      });
      animation.finished.then(
        () => exitedRef.current?.(),
        () => {},
      );
      return;
    }
    if (previous === true) {
      // Revived mid-exit: turn around from wherever it is.
      animatePose(el, null, REST, { spring: spec.spring });
    } else if (previous === null && animateIn) {
      animatePose(el, spec.enter(direction), REST, { spring: spec.spring, delay });
    }
    // The pose is chosen once per state change, not on every prop change.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [leaving]);

  return (
    <div
      ref={ref}
      inert={leaving || undefined}
      aria-hidden={leaving || undefined}
      className={cx("col-start-1 row-start-1 min-w-0", leaving && "pointer-events-none", className)}
    >
      {children}
    </div>
  );
}

// ---------------------------------------------------------------------------
// Presence for keyed lists (chips): removed items stay in place long enough to
// fold away, so their neighbours glide into the gap instead of jumping.

export interface PresentItem<T> {
  item: T;
  key: string;
  leaving: boolean;
}

export function usePresenceList<T>(
  items: readonly T[],
  keyOf: (item: T) => string,
): [PresentItem<T>[], (key: string) => void] {
  const [rendered, setRendered] = useState<PresentItem<T>[]>(() =>
    items.map((item) => ({ item, key: keyOf(item), leaving: false })),
  );
  const [source, setSource] = useState(items);

  if (source !== items) {
    setSource(items);
    const nextKeys = new Set(items.map(keyOf));
    const merged: PresentItem<T>[] = items.map((item) => ({
      item,
      key: keyOf(item),
      leaving: false,
    }));
    rendered.forEach((entry, index) => {
      if (!nextKeys.has(entry.key)) {
        merged.splice(Math.min(index, merged.length), 0, { ...entry, leaving: true });
      }
    });
    setRendered(merged);
  }

  const remove = useCallback(
    (key: string) =>
      setRendered((list) => list.filter((entry) => !(entry.leaving && entry.key === key))),
    [],
  );
  return [rendered, remove];
}

/**
 * Runs `[data-stagger]` descendants of `ref` in from `from`, one after another,
 * whenever `trigger` changes (and once on mount when `onMount` is set).
 */
export function useStaggerIn(
  ref: RefObject<HTMLElement | null>,
  trigger: unknown,
  { from = { opacity: 0, y: 6, blur: 4 }, step = 34, delay = 40, onMount = true } = {},
): void {
  const first = useRef(true);
  useLayoutEffect(() => {
    const isFirst = first.current;
    first.current = false;
    if (isFirst && !onMount) return;
    const root = ref.current;
    if (!root) return;
    const items = root.querySelectorAll<HTMLElement>("[data-stagger]");
    items.forEach((item, index) => {
      animatePose(item, from, REST, { spring: springs.content, delay: delay + index * step });
    });
    // `from`, `step` and `delay` are constants at every call site.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [trigger]);
}
