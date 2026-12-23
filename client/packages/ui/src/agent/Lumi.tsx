// Lumi, Lumilio Agent's mascot (DESIGN.md "Lumi"): the one coloured drawing in
// the interface. Its pose is the Agent's state, so it changes only when the
// Agent does.
import { computed, createMotion, effect, Image, linkedSignal, reduceMotion, untracked, View, type Accessor, type ViewStyle } from "nsh";
import { LUMI_GRID, LUMI_POSES, lumiRuns, type LumiPose } from "./lumiSprites";

/** What the Agent is doing, as Lumi shows it. */
export type LumiState = "unavailable" | "ready" | "listening" | "working" | "waiting" | "succeeded";

/** Points a cell takes: a whole number, so the pixels stay square. */
const CELL = 2;
/** The outline, in points. */
const LINE = 1;
/** Lumi's box, the outline included. */
const SIZE = LUMI_GRID * CELL + 2 * LINE;

// The artwork's own colours, the same in both themes. The outline takes the
// eyes' colour: it holds the white body on a light surface and disappears into
// a dark one, which is the ground the artwork was drawn on.
const BODY = "#EEEBE3";
const INK = "#15171D";
const BLUSH = "#F2A7A0";

const FRAMES = Object.keys(LUMI_POSES) as LumiPose[];

const rect = (x: number, y: number, w: number, h: number) => `M${x} ${y}h${w}v${h}h${-w}Z`;

function frame(pose: LumiPose, index: number): string {
  const x = (cell: number) => index * SIZE + LINE + cell * CELL;
  const y = (cell: number) => LINE + cell * CELL;
  const fill = (colour: string, cells: string) => {
    const d = lumiRuns(pose, (cell) => cells.includes(cell)).map(([column, row, length]) => rect(x(column), y(row), length * CELL, CELL));
    return `<path fill="${colour}" d="${d.join("")}"/>`;
  };
  const outline = lumiRuns(pose, (cell) => cell !== ".").map(
    ([column, row, length]) => rect(x(column) - LINE, y(row), length * CELL + 2 * LINE, CELL) + rect(x(column), y(row) - LINE, length * CELL, CELL + 2 * LINE),
  );
  return `<path fill="${INK}" d="${outline.join("")}"/>${fill(BODY, "W")}${fill(INK, "K")}${fill(BLUSH, "P")}`;
}

/** Every pose side by side in one image, so a change of pose never waits for a picture to decode. */
const SHEET =
  "data:image/svg+xml;utf8," +
  encodeURIComponent(`<svg xmlns="http://www.w3.org/2000/svg" width="${FRAMES.length * SIZE}" height="${SIZE}" viewBox="0 0 ${FRAMES.length * SIZE} ${SIZE}">${FRAMES.map(frame).join("")}</svg>`);

function Frame(props: { pose: LumiPose; opacity: ViewStyle["opacity"] }) {
  return (
    <View class="absolute inset-0 overflow-hidden" style={{ opacity: props.opacity }}>
      <Image src={SHEET} fadeDuration={0} style={{ position: "absolute", top: 0, left: -FRAMES.indexOf(props.pose) * SIZE, width: FRAMES.length * SIZE, height: SIZE }} />
    </View>
  );
}

/** One hop, one cell high. */
const HOP_MS = 640;
/** Hops as a pose begins: until the work ends, or once or twice for an event. */
const HOPS: Partial<Record<LumiPose, number | "infinite">> = { jump: "infinite", surprised: 1, happy: 2 };
// Off the ground or on it, with nothing between, as pixel art moves.
const HOP = [
  { offset: 0, value: 0 },
  { offset: 0.2, value: 0 },
  { offset: 0.2, value: -CELL },
  { offset: 0.7, value: -CELL },
  { offset: 0.7, value: 0 },
  { offset: 1, value: 0 },
];

/** How long a finished run is celebrated before Lumi settles. */
const CHEER_MS = 1600;

const POSES: Record<Exclude<LumiState, "succeeded">, LumiPose> = {
  unavailable: "sleep",
  ready: "idle",
  listening: "curious",
  working: "jump",
  waiting: "surprised",
};

/**
 * The pose for the Agent's state. A run that succeeds while it is watched is
 * celebrated once; Lumi then takes the pose of `settled`, as it does at once
 * for a run that had already ended.
 */
export function lumiPose(state: Accessor<LumiState>, settled: "ready" | "listening"): Accessor<LumiPose> {
  let last = untracked(state);
  const cheering = linkedSignal<boolean>(() => {
    const next = state();
    const ended = next === "succeeded" && (last === "working" || last === "waiting");
    last = next;
    return ended;
  });
  effect(() => {
    if (!cheering()) return;
    const timer = setTimeout(() => cheering.set(false), CHEER_MS);
    return () => clearTimeout(timer);
  });
  return computed(() => {
    if (cheering()) return "happy";
    const now = state();
    return POSES[now === "succeeded" ? settled : now];
  });
}

/** Lumi in one pose. Decorative: the words beside it say the state. */
export function Lumi(props: { pose: LumiPose }) {
  const hop = createMotion();
  effect(() => {
    const iterations = HOPS[props.pose];
    const still = reduceMotion();
    hop.reset();
    if (iterations && !still) void hop.play({ duration: HOP_MS, iterations, keyframes: { translateY: HOP } });
  });
  // While working Lumi stands between hops and tucks its feet in the air;
  // under reduced motion it holds the jump.
  const working = () => props.pose === "jump";
  const inAir = hop.translateY.interpolate({ inputRange: [-CELL, 0], outputRange: [1, 0] });
  const onGround = hop.translateY.interpolate({ inputRange: [-CELL, 0], outputRange: [0, 1] });
  return (
    <View testID={`lumi-${props.pose}`} accessibilityElementsHidden class="shrink-0" style={{ width: SIZE, height: SIZE, transform: hop.transform }}>
      <Frame pose={working() ? "idle" : props.pose} opacity={!working() ? 1 : reduceMotion() ? 0 : onGround} />
      <If when={working()}>
        <Frame pose="jump" opacity={reduceMotion() ? 1 : inAir} />
      </If>
    </View>
  );
}
