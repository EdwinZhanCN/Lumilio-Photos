// Shared motion tokens, Tailwind transition classes, springs, and reduced-
// motion helpers for lumilio-ui and the app (frontend-nsh-idioms.md Phase 1).
//
// `theme.json` holds the raw durations as numbers (nsh does not accept number
// tokens in `duration-(--token)`, S13). Every CSS transition class lives here
// with `motion-reduce:transition-none` so `gate.mjs lint` rejects raw
// `duration-*` classes and transitions missing a reduced-motion guard.
import { createAnimatedValue, Easing, effect, reduceMotion, token, untracked, type Accessor, type AnimatedValue } from "nsh";

/** Raw theme motion durations in milliseconds. */
export const motionDuration = {
  fast: () => token("motion-fast"),
  fastExit: () => token("motion-fast-exit"),
  base: () => token("motion-base"),
  baseExit: () => token("motion-base-exit"),
  slow: () => token("motion-slow"),
  slowExit: () => token("motion-slow-exit"),
} as const;

/** Short fade for newly decoded wall thumbnails (0 under reduced motion). */
export const GALLERY_TILE_FADE_MS = 120;
export const tileFadeDuration = () => (reduceMotion() ? 0 : GALLERY_TILE_FADE_MS);

/** Shared spring configs (physics match AgentIsland's shell and popups). */
export const motionSpring = {
  islandOpen: { stiffness: 280, damping: 24 },
  islandClose: { stiffness: 360, damping: 32 },
  snappy: { stiffness: 360, damping: 32 },
  gentle: { stiffness: 280, damping: 26 },
} as const;

/**
 * Shared Tailwind transition classes. Every class pairs its duration with
 * `ease-out` and `motion-reduce:transition-none`.
 */
export const motion = {
  colorsFast: "transition-colors duration-[100ms] ease-out motion-reduce:transition-none",
  colors: "transition-colors duration-[120ms] ease-out motion-reduce:transition-none",
  colorsSlow: "transition-colors duration-[240ms] ease-out motion-reduce:transition-none",
  opacity: "transition-opacity duration-[180ms] ease-out motion-reduce:transition-none",
  transform: "transition-transform duration-[180ms] ease-out motion-reduce:transition-none",
  press: "transition-all duration-[120ms] ease-out active:scale-[0.97] motion-reduce:transition-none motion-reduce:active:scale-100",
  pressSurface: "transition-transform duration-[120ms] ease-out group-active:scale-[0.97] motion-reduce:transition-none motion-reduce:group-active:scale-100",
  popup: "transition-all duration-[120ms] ease-out motion-reduce:transition-none",
  popupStarting: "opacity-0 scale-95",
  popupEnding: "opacity-0 scale-95",
  toast: "transition-all duration-[180ms] ease-out motion-reduce:transition-none",
} as const;

/**
 * Drives an `AnimatedValue` toward a reactive target: jumps immediately when
 * `reduceMotion()` is enabled, otherwise glides with `timing` or `spring`.
 */
export function follow(
  target: Accessor<number>,
  options?: {
    duration?: () => number;
    spring?: { stiffness: number; damping: number; mass?: number };
    easing?: Easing;
  },
): AnimatedValue {
  const value = createAnimatedValue(untracked(target));
  let initialized = false;
  effect(() => {
    const next = target();
    if (!initialized) {
      initialized = true;
      value.set(next);
      return;
    }
    if (reduceMotion()) {
      value.set(next);
      return;
    }
    if (options?.spring) {
      void value.spring(next, options.spring);
      return;
    }
    void value.timing(next, {
      duration: options?.duration ? options.duration() : motionDuration.base(),
      easing: options?.easing ?? Easing.out(Easing.cubic),
    });
  });
  return value;
}
