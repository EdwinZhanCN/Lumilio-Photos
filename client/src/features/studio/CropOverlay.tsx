// web/'s CropOverlay on nsh: the crop box over the whole photo, in source
// pixels. Dragging inside moves it; dragging one of its eight handles resizes
// it, free or held to the chosen aspect (cropMath, copied from web/). The box
// follows the pointer live (onLive) and commits once on release (onCommit),
// so one drag is one Undo. Works in the unrotated photo, as the preview
// rotates the clipped photo afterwards. Drawn as web/'s: a hairline on-media
// box with a scrim outline, the thirds grid, and eight small square handles
// (a 28 px target each), the one being dragged in the accent.
import { PanResponder, signal, View } from "nsh";
import { moveCropRect, resizeCropRect, type CropHandle, type CropRect } from "./cropMath";

const HANDLES: { key: CropHandle; x: number; y: number }[] = [
  { key: "nw", x: 0, y: 0 },
  { key: "n", x: 0.5, y: 0 },
  { key: "ne", x: 1, y: 0 },
  { key: "e", x: 1, y: 0.5 },
  { key: "se", x: 1, y: 1 },
  { key: "s", x: 0.5, y: 1 },
  { key: "sw", x: 0, y: 1 },
  { key: "w", x: 0, y: 0.5 },
];
const TARGET = 28;
const MARK = 10;

export function CropOverlay(props: {
  /** The photo in source pixels, and the display scale (display px per source px). */
  source: { width: number; height: number };
  scale: number;
  rect: () => CropRect;
  aspect: () => number | null;
  onLive: (rect: CropRect) => void;
  onCommit: (start: CropRect, rect: CropRect) => void;
}) {
  let start: CropRect = props.rect();
  let last: CropRect = start;
  const active = signal<CropHandle | "move" | null>(null);
  const responder = (key: CropHandle | "move", change: (dx: number, dy: number) => CropRect) =>
    PanResponder.create({
      onStartShouldSetPanResponder: () => true,
      onPanResponderGrant: () => {
        start = props.rect();
        last = start;
        active.set(key);
      },
      onPanResponderMove: (_event, gesture) => {
        last = change(gesture.dx / props.scale, gesture.dy / props.scale);
        props.onLive(last);
      },
      onPanResponderRelease: () => {
        active.set(null);
        props.onCommit(start, last);
      },
      onPanResponderTerminate: () => {
        active.set(null);
        props.onCommit(start, last);
      },
    }).panHandlers;
  const move = responder("move", (dx, dy) => moveCropRect(start, props.source, dx, dy));
  const handles = HANDLES.map((handle) => ({
    ...handle,
    pan: responder(handle.key, (dx, dy) => resizeCropRect(start, handle.key, { x: start.x + start.width * handle.x + dx, y: start.y + start.height * handle.y + dy }, props.source, props.aspect())),
  }));
  const box = () => {
    const r = props.rect();
    return { left: r.x * props.scale, top: r.y * props.scale, width: r.width * props.scale, height: r.height * props.scale };
  };
  return (
    <View testID="crop-overlay" style={{ position: "absolute", left: 0, top: 0, width: props.source.width * props.scale, height: props.source.height * props.scale }}>
      {/* The photo outside the box, dimmed. */}
      <View class="bg-scrim" style={{ position: "absolute", left: 0, top: 0, right: 0, height: box().top }} />
      <View class="bg-scrim" style={{ position: "absolute", left: 0, top: box().top + box().height, right: 0, bottom: 0 }} />
      <View class="bg-scrim" style={{ position: "absolute", left: 0, top: box().top, width: box().left, height: box().height }} />
      <View class="bg-scrim" style={{ position: "absolute", left: box().left + box().width, top: box().top, right: 0, height: box().height }} />
      <View testID="crop-box" {...move} class="border border-on-media outline-1 outline-scrim" style={{ position: "absolute", ...box() }}>
        {/* The thirds grid. */}
        <View class="bg-on-media opacity-50" style={{ position: "absolute", top: 0, bottom: 0, left: box().width / 3, width: 1 }} />
        <View class="bg-on-media opacity-50" style={{ position: "absolute", top: 0, bottom: 0, left: (box().width * 2) / 3, width: 1 }} />
        <View class="bg-on-media opacity-50" style={{ position: "absolute", left: 0, right: 0, top: box().height / 3, height: 1 }} />
        <View class="bg-on-media opacity-50" style={{ position: "absolute", left: 0, right: 0, top: (box().height * 2) / 3, height: 1 }} />
        {handles.map((handle) => (
          <View
            testID={`crop-handle-${handle.key}`}
            {...handle.pan}
            class="items-center justify-center"
            style={{ position: "absolute", width: TARGET, height: TARGET, left: box().width * handle.x - TARGET / 2, top: box().height * handle.y - TARGET / 2 }}
          >
            <View class={`outline-1 outline-scrim ${active() === handle.key ? "bg-accent" : "bg-on-media"}`} style={{ width: MARK, height: MARK }} />
          </View>
        ))}
      </View>
    </View>
  );
}
