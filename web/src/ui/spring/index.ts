/**
 * The spring kit: live springs for geometry that must turn around mid-flight,
 * baked springs for one-shot WAAPI poses, `Swap` for keyed content changes,
 * presence for keyed lists, and the gliding highlight for pickers. The agent
 * surfaces are built from it; anything else that needs interruptible motion
 * may use it too. Every piece honours reduced motion by falling back to an
 * opacity change.
 */
export {
  springs,
  bake,
  clamp,
  lerp,
  prefersReducedMotion,
  rubberBand,
  rubberBandInverse,
  solveSpring,
  Spring,
  type BakedSpring,
  type SpringConfig,
} from "./spring";
export { useSpring } from "./useSpring";
export {
  EXIT_EASING,
  OUT_EASING,
  REST,
  Swap,
  animatePose,
  freeze,
  poseKeyframe,
  usePresenceList,
  useStaggerIn,
  type Pose,
  type PresentItem,
  type SwapProps,
  type SwapVariant,
} from "./presence";
export { GlideHighlight } from "./GlideHighlight";
export { Appear } from "./Appear";
