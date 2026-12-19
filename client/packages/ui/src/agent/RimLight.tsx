// Constant-speed rounded-rect perimeter rim light for AgentIsland,
// ApprovalCard, and AgentComposer (mirrors web/src/ui/agent/RimLight.tsx).
//
// Drawn natively on nsh's <Canvas> using animated lineDashOffset and
// globalAlpha, so the comet runs on the UI thread with zero JS per-frame
// loops, follows live theme tokens and geometry changes, and honors
// reduceMotion().
import {
  Animated,
  Canvas,
  cleanup,
  computed,
  createAnimatedValue,
  Easing,
  effect,
  linkedSignal,
  reduceMotion,
  signal,
  token,
  untracked,
  View,
  type CompositeAnimation,
} from "nsh";

export type RimMode = "off" | "run" | "wait";

/** Rim-light travel speed along the perimeter in points per second. */
const RUN_SPEED = 390;
const WAIT_SPEED = 150;
/** Share of the perimeter occupied by one comet body. */
const SNAKE_SHARE = 0.36;
/** Padding around the box so the soft halo fits inside the canvas. */
const GLOW_PAD = 6;
/** Stroke width of the crisp rim band. */
const BAND = 2;
/** The comet's loop restarts only when the perimeter moves by a whole step,
 * not on every frame of the island's spring morph. */
const PERIMETER_STEP = 24;

function perimeterOf(width: number, height: number, radius: number): number {
  const r = Math.min(radius, width / 2, height / 2);
  return 2 * Math.max(0, width - 2 * r) + 2 * Math.max(0, height - 2 * r) + 2 * Math.PI * r;
}

export function RimLight(props: { mode: RimMode; radius: number }) {
  // What the canvas shows: follows a lit mode at once and holds the last lit
  // mode while the exit fade runs; the fade timer then sets it "off". No
  // effect writes it (nsh reports signal writes inside effects).
  let lit: RimMode = "off";
  const shown = linkedSignal<RimMode>(() => {
    const mode = props.mode;
    if (mode !== "off") lit = mode;
    return lit;
  });
  // The wrapper's size, from layout events, so draw() never writes a signal.
  const size = signal({ width: 0, height: 0 });
  const measuredPerimeter = computed(() => {
    const w = size().width - GLOW_PAD * 2;
    const h = size().height - GLOW_PAD * 2;
    if (w <= 4 || h <= 4) return 800;
    const exact = perimeterOf(w, h, Math.min(props.radius, w / 2, h / 2));
    return Math.max(PERIMETER_STEP, Math.round(exact / PERIMETER_STEP) * PERIMETER_STEP);
  });
  const fade = createAnimatedValue(props.mode === "off" ? 0 : 1);
  const lap = createAnimatedValue(0);
  const breath = createAnimatedValue(1);

  let lapAnim: CompositeAnimation | null = null;
  let breathAnim: CompositeAnimation | null = null;
  let fadeTimer: ReturnType<typeof setTimeout> | null = null;

  const stopLoops = () => {
    lapAnim?.stop();
    lapAnim = null;
    breathAnim?.stop();
    breathAnim = null;
  };

  const clearFadeTimer = () => {
    if (fadeTimer !== null) {
      clearTimeout(fadeTimer);
      fadeTimer = null;
    }
  };

  cleanup(() => {
    stopLoops();
    clearFadeTimer();
  });

  // Fade in/out and hold the canvas mounted until the exit fade settles.
  effect(() => {
    const mode = props.mode;
    const reduced = reduceMotion();
    clearFadeTimer();
    if (mode !== "off") {
      void fade.timing(1, {
        duration: reduced ? 100 : 360,
        easing: Easing.out(Easing.cubic),
      });
      return;
    }
    if (untracked(shown) === "off") return;
    const outMs = reduced ? 120 : 620;
    void fade.timing(0, {
      duration: outMs,
      easing: Easing.inOut(Easing.sin),
    });
    fadeTimer = setTimeout(() => {
      fadeTimer = null;
      if (props.mode === "off") shown.set("off");
    }, outMs + 20);
  });

  // Drive the constant-speed perimeter travel and wait breath natively.
  effect(() => {
    const active = shown();
    const reduced = reduceMotion();
    const perimeter = Math.max(120, measuredPerimeter());
    stopLoops();
    if (active === "off") return;

    if (reduced) {
      lap.set(0.15);
      breath.set(active === "run" ? 1 : 0.78);
      return;
    }

    const speed = active === "run" ? RUN_SPEED : WAIT_SPEED;
    const lapMs = Math.max(600, Math.round((perimeter / speed) * 1000));
    lap.set(0);
    lapAnim = Animated.loop(
      Animated.timing(lap, {
        toValue: 1,
        duration: lapMs,
        easing: Easing.linear,
      }),
    );
    void lapAnim.start();

    if (active === "wait") {
      breath.set(0.5);
      breathAnim = Animated.loop(
        Animated.keyframes(breath, {
          keyframes: [0.48, 1, 0.48],
          duration: 2400,
          easing: Easing.inOut(Easing.sin),
        }),
      );
      void breathAnim.start();
    } else {
      breath.set(1);
    }
  });

  return (
    <View
      accessibilityElementsHidden
      style={{
        position: "absolute",
        left: -GLOW_PAD,
        right: -GLOW_PAD,
        top: -GLOW_PAD,
        bottom: -GLOW_PAD,
        opacity: fade,
        pointerEvents: "none",
      }}
      onLayout={(e) => size.set({ width: e.bounds.size.width, height: e.bounds.size.height })}
    >
      <If when={shown() !== "off"}>
        <Canvas
          style={{ flex: 1, pointerEvents: "none" }}
          draw={(cx, size) => {
            const active = shown();
            if (active === "off") return;
            const w = size.width - GLOW_PAD * 2;
            const h = size.height - GLOW_PAD * 2;
            if (w <= 4 || h <= 4) return;
            const r = Math.min(props.radius, w / 2, h / 2);
            const perimeter = Math.max(perimeterOf(w, h, r), 1);

            const running = active === "run";
            const baseColor = token("border-strong");
            const lightColor = running ? token("accent") : token("warning");

            // Base rim standing in for the shell's transparent border while lit.
            cx.strokeStyle = baseColor;
            cx.lineWidth = BAND;
            cx.lineCap = "round";
            cx.beginPath();
            cx.roundRect(GLOW_PAD, GLOW_PAD, w, h, r);
            cx.stroke();

            // Layered tapered dashes give the comet a bright core and soft ends.
            const period = running ? perimeter : perimeter / 2;
            const maxBody = Math.min(perimeter * SNAKE_SHARE, period * 0.72);
            const travel = lap.interpolate({
              inputRange: [0, 1],
              outputRange: [0, -perimeter],
            });

            const strokeBand = (width: number, share: number, alphaScale: number, blur = 0) => {
              const dash = Math.max(6, maxBody * share);
              const gap = Math.max(4, period - dash);
              const centerShift = (maxBody - dash) / 2;
              cx.strokeStyle = lightColor;
              cx.lineWidth = width;
              cx.lineCap = "round";
              cx.shadowColor = blur > 0 ? lightColor : "transparent";
              cx.shadowBlur = blur;
              cx.globalAlpha = breath.mul(alphaScale);
              cx.setLineDash([dash, gap]);
              cx.lineDashOffset = travel.sub(centerShift);
              cx.beginPath();
              cx.roundRect(GLOW_PAD, GLOW_PAD, w, h, r);
              cx.stroke();
            };

            // Outer halo + tapered body (tail/halo -> mid -> bright core).
            strokeBand(5.5, 0.96, 0.16, 4);
            strokeBand(BAND + 0.5, 0.92, 0.35);
            strokeBand(BAND, 0.62, 0.72);
            strokeBand(BAND, 0.34, 1);

            cx.setLineDash([]);
            cx.shadowBlur = 0;
            cx.shadowColor = "transparent";
            cx.globalAlpha = 1;
          }}
        />
      </If>
    </View>
  );
}
