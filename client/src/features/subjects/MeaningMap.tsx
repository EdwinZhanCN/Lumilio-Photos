// The map of meaning: every asset a square of its colour at the place its
// meaning gives it, a picture once there is room for one (a small one from a
// sheet, then one of its own). While there is not, each subject shows by a
// cover, one of its own pictures, with its name under it; closer in only the
// names stay. A press on a cover, a name or a square chooses its subject, and
// one on a picture opens it.
//
// As on the map of places (platform/tile-map), the platform moves it: a
// drawing is made once for a `shot` (where the camera looks, and some way
// around), and `panX`, `panY`, `scale` and a pinch move that drawing without
// asking JS. Every move ends in a new frame, drawn sharp again; one that
// leaves the shot before it ends takes another on its way.
import {
  Canvas,
  colorScheme,
  computed,
  createAnimatedValue,
  effect,
  Image,
  platform,
  reduceMotion,
  signal,
  Text,
  token,
  untracked,
  View,
  type AnimatedValue,
  type CanvasRenderingContext2D,
  type KeyEvent,
  type PinchEvent,
  type WheelEvent,
} from "nsh";
import { t } from "nsh/i18n";
import { Icon, IconButton } from "lumilio-ui";
import { assetUrls, mediaToken } from "../../lib/assets";
import type { Arrival, Waiting } from "./data";
import { countsIn, NAME_HEIGHT, placeNames, stepInto, withInner, type PlacedName, type Region } from "./regions";
import {
  color as colorOf,
  contains,
  density,
  FIT,
  fitScale,
  grow,
  nearest,
  oneByOne,
  rowsIn,
  scaleLimits,
  SIDE,
  tileEdge,
  WAITING_HEIGHT,
  waitingPlaces,
  type Box,
  type Points,
  type Size,
} from "./scene";
import { PICTURE, Shelf, Sheets } from "./sheets";

/** A tile this large shows its small picture. */
const SHEET_FROM = 18;
/** Sheets that come within this time are drawn together. */
const SHEETS_MS = 100;
/** A tile this large shows a picture of its own, sharper than a sheet's, while no more than this many do. */
const PICTURE_FROM = 48;
const MAX_PICTURES = 200;
/** How far past its edge the middle of the view may go, of the map's side. */
const BEYOND = 0.25;
/** Drawn around what shows, of its size. */
const AROUND = 0.25;
/** What is not in the chosen subject. */
const UNLIT = 0.14;
/** A chosen subject is gone to until its tiles are about this large, never closer. */
const CLOSEST = 64;
const DIM_MS = 180;
const ZOOM_MS = 250;
/** A drag let go slower than this (points a second) stops at once; COAST is the speed a map keeps each millisecond. */
const COAST_FROM = 60;
const COAST = 0.996;
/** A coast is over once it moves less than this in a look: its end is too slow to see. */
const COAST_END = 2;
const LOOK_MS = 120;
/** An asset that was just read flies from the foot to its place, one shortly after another. */
const FLIGHT_MS = 700;
const STAGGER_MS = 120;
const RING_MS = 420;
const MAX_FLIGHTS = 60;
const ARC = 46;

/** Where two fingers can pinch the map, the platform does it, around the middle; elsewhere a touchpad's pinch is heard (onPinch). */
const TOUCH = platform.os === "web" || platform.os === "ios" || platform.os === "android";

type Point = { x: number; y: number };
/** Where the map stands while the animated values rest: the map at `scale`, with its point `x`, `y` at the top left corner. */
type Frame = { scale: number; x: number; y: number };
/** What the animated values hold. */
type Shift = { x: number; y: number; scale: number };
/** What a drawing was made for: the values then, what showed, and all it holds. */
type Shot = { frame: Frame; at: Shift; scale: number; view: Box; box: Box };
type Flight = { asset: Arrival; from: Point; way: AnimatedValue; ring: AnimatedValue };

const color = (value: number) => colorOf(value, token("fg-faint") as string);
const REST: Shift = { x: 0, y: 0, scale: 1 };
const clamp = (value: number, least: number, most: number) => Math.min(most, Math.max(least, value));

export type MeaningMapProps = {
  /** Another object is another map; assets that join it are put in by the map itself. */
  points: Points;
  arrived: Arrival[];
  regions: Region[];
  waiting: Waiting;
  /** How many assets each region has, by index. */
  totals: number[];
  /** The row whose picture is each region's cover, by index. */
  covers: number[];
  /** The index of the chosen region, -1 for none: the map goes to it and dims the rest. */
  chosen: number;
  label: string;
  /** How much of the lower edge something else covers. */
  foot: number;
  onChoose: (region: number) => void;
  onOpen: (asset: string) => void;
  /** Called each time assets joined `points`. */
  onJoined: () => void;
};

export function MeaningMap(props: MeaningMapProps) {
  const panX = createAnimatedValue(0);
  const panY = createAnimatedValue(0);
  const scale = createAnimatedValue(1);
  const fingers = createAnimatedValue(1);
  const size = signal<Size>({ width: 0, height: 0 });
  const shot = signal<Shot | null>(null);
  /** Counts the times assets joined `points`. */
  const joined = signal(0);
  /** The asset under the pointer, by row, and the region whose cover or name is. */
  const hovered = signal(-1);
  const named = signal(-1);
  const flights = signal<Flight[]>([]);

  let frame: Frame | null = null;
  let shift = REST;
  // `drag`, `coast` and `pinch` run in the platform, `zoom` is a timed move,
  // `follow` is a wheel's or a touchpad's, moved from JS.
  let mode: "rest" | "drag" | "coast" | "pinch" | "zoom" | "follow" = "rest";
  // Every move takes a number, so what an earlier one awaited does nothing.
  let turn = 0;
  let follower: ReturnType<typeof setInterval> | undefined;
  let idle: ReturnType<typeof setTimeout> | undefined;
  let gone = false;
  /** A hand moved the map: it no longer fits itself to its size. */
  let moved = false;
  /** The scale a timed move goes to, which the next press of a button goes on from. */
  let aim = 0;
  /** A press that stopped the map is no press on an asset. */
  let stopping = false;

  /** What the values come to on the screen, a pinch being around the middle. */
  const on = computed(() => {
    const { width, height } = size();
    const around = (pan: AnimatedValue, length: number) => pan.mul(fingers).add(fingers.mul(-length / 2).add(length / 2));
    return { x: around(panX, width), y: around(panY, height), scale: scale.mul(fingers) };
  });

  // --- The camera ---

  const scaleOf = (at: Shift) => frame!.scale * at.scale;
  const viewOf = (at: Shift): Box => {
    const k = SIDE / scaleOf(at);
    const left = (frame!.x * at.scale - at.x) * k;
    const top = (frame!.y * at.scale - at.y) * k;
    return { left, top, right: left + size().width * k, bottom: top + size().height * k };
  };
  const limits = () => scaleLimits(size(), props.points.ids.length);
  /** The values that put the place `x`, `y` in the middle at `wanted`, both kept in bounds. */
  const shiftTo = (x: number, y: number, wanted: number): Shift => {
    const { min, max } = limits();
    const next = clamp(wanted, min, max);
    const hold = (at: number) => clamp(at / SIDE, -BEYOND, 1 + BEYOND) * next;
    const by = next / frame!.scale;
    return { x: size().width / 2 - hold(x) + frame!.x * by, y: size().height / 2 - hold(y) + frame!.y * by, scale: by };
  };
  const bounded = (at: Shift) => {
    const view = viewOf(at);
    return shiftTo((view.left + view.right) / 2, (view.top + view.bottom) / 2, scaleOf(at));
  };
  /** The values that are `by` times as large, with the point `p` of the screen staying put. */
  const shiftAround = (p: Point, by: number): Shift => {
    const { min, max } = limits();
    const k = clamp(scaleOf(shift) * by, min, max) / scaleOf(shift);
    return { x: p.x - (p.x - shift.x) * k, y: p.y - (p.y - shift.y) * k, scale: shift.scale * k };
  };
  const put = (at: Shift) => {
    shift = at;
    panX.set(at.x);
    panY.set(at.y);
    scale.set(at.scale);
  };
  const take = (at: Shift, drawnAt = scaleOf(at), box = viewOf(at)) => shot.set({ frame: frame!, at, scale: drawnAt, view: viewOf(at), box: grow(box, AROUND) });
  /** Draws for where the values are, unless what is drawn still does. */
  function cover(at: Shift) {
    const view = viewOf(at);
    const last = shot();
    if (last && last.frame === frame && contains(last.box, view) && Math.abs(Math.log2(scaleOf(at) / last.scale)) < 0.4) return;
    take(at);
  }

  const read = async (): Promise<Shift> => {
    const [x, y, s, pinched] = await Promise.all([panX.getValue(), panY.getValue(), scale.getValue(), fingers.getValue()]);
    return { x: x * pinched + (size().width / 2) * (1 - pinched), y: y * pinched + (size().height / 2) * (1 - pinched), scale: s * pinched };
  };
  /** Stops whatever moves the map, and knows where it stopped; false while a hand holds it. */
  async function halt(): Promise<boolean> {
    if (!frame || mode === "drag" || mode === "pinch") return false;
    if (mode === "rest" || mode === "follow") return true;
    const mine = ++turn;
    const [x, y, s] = await Promise.all([panX.stop(), panY.stop(), scale.stop()]);
    if (mine !== turn || gone) return false;
    clearInterval(follower);
    mode = "rest";
    shift = { x: x.value, y: y.value, scale: s.value };
    return true;
  }
  /** While the platform moves the map, the drawing follows a few times a second. */
  function track() {
    clearInterval(follower);
    const mine = turn;
    let last: Shift | null = null;
    follower = setInterval(async () => {
      const at = await read();
      if (mine !== turn || gone) return;
      if (mode === "coast" && last && Math.hypot(at.x - last.x, at.y - last.y) < COAST_END) return void stop();
      last = at;
      cover(at);
    }, LOOK_MS);
  }
  /** The end of every move: a new frame where the map is, drawn for it. */
  function settle(at: Shift) {
    clearInterval(follower);
    clearTimeout(idle);
    turn++;
    mode = "rest";
    frame = { scale: scaleOf(at), x: frame!.x * at.scale - at.x, y: frame!.y * at.scale - at.y };
    fingers.set(1);
    put(REST);
    take(REST);
  }
  /** The end of a move by hand, which may have gone too far. */
  function land(at: Shift) {
    const to = bounded(at);
    if (Math.hypot(to.x - at.x, to.y - at.y) < 1 && Math.abs(to.scale / at.scale - 1) < 1e-3) return settle(at);
    settle(at);
    void glide(bounded(REST));
  }
  /** Stops a coasting map where it is. */
  const stop = async () => {
    if (await halt()) land(shift);
  };
  async function stopDrag() {
    const mine = ++turn;
    const at = await read();
    if (mine === turn && !gone) land(at);
  }
  /** Moves to `to` in one timed step. */
  async function glide(to: Shift) {
    clearTimeout(idle);
    if (reduceMotion()) return settle(to);
    const mine = ++turn;
    mode = "zoom";
    aim = scaleOf(to);
    // One drawing for the whole way, as coarse as its widest end.
    const a = viewOf(shift);
    const b = viewOf(to);
    take(shift, Math.min(scaleOf(shift), scaleOf(to)), { left: Math.min(a.left, b.left), top: Math.min(a.top, b.top), right: Math.max(a.right, b.right), bottom: Math.max(a.bottom, b.bottom) });
    const timing = { duration: ZOOM_MS, easing: "easeOut" as const };
    await Promise.all([panX.timing(to.x, timing), panY.timing(to.y, timing), scale.timing(to.scale, timing)]);
    if (mine === turn && !gone) settle(to);
  }
  async function go(to: () => Shift) {
    hovered.set(-1);
    if (await halt()) await glide(to());
  }
  const middle = (): Point => ({ x: size().width / 2, y: size().height / 2 });
  const zoomBy = (by: number) => {
    if (!frame) return;
    moved = true;
    const wanted = (mode === "zoom" ? aim : scaleOf(shift)) * by;
    void go(() => bounded(shiftAround(middle(), wanted / scaleOf(shift))));
  };
  /** How much of the lower edge the assets that wait take, over the foot. */
  const reserved = () => (waiting().places.length > 0 ? lowest() + WAITING_HEIGHT : 0);
  /** The size the map fits into, and the values that put a place in its middle. */
  const room = (): Size => ({ width: size().width, height: size().height - reserved() });
  const centred = (x: number, y: number, wanted: number) => shiftTo(x, y + (reserved() / 2 / wanted) * SIDE, wanted);
  const whole = () => centred(SIDE / 2, SIDE / 2, fitScale(room()));
  /** Where a map nobody moved stands: at the chosen subject, else all of it. */
  const home = () => {
    const region = props.regions[props.chosen];
    if (!region) return whole();
    const { width, height } = room();
    const wanted = FIT * SIDE * Math.min(width / Math.max(region.right - region.left, 1), height / Math.max(region.bottom - region.top, 1));
    return centred((region.left + region.right) / 2, (region.top + region.bottom) / 2, Math.min(wanted, CLOSEST / tileEdge(props.points.ids.length, 1)));
  };
  const goHome = () => {
    if (mode === "drag" || mode === "pinch") return;
    moved = false;
    void go(home);
  };
  /** Chooses a region, or shows it again when it is chosen already. */
  const choose = (region: number) => {
    if (region === props.chosen) goHome();
    else props.onChoose(region);
  };

  // --- Hands ---

  async function coast(velocity: Point) {
    if (reduceMotion() || Math.hypot(velocity.x, velocity.y) < COAST_FROM) return stopDrag();
    const mine = ++turn;
    mode = "coast";
    track();
    await Promise.all([panX.decay({ velocity: velocity.x, deceleration: COAST }), panY.decay({ velocity: velocity.y, deceleration: COAST })]);
    if (mine === turn) await stopDrag();
  }
  /** A move JS makes itself, event by event, until `quiet` ms pass without one. */
  function nudge(at: Shift, quiet = 160) {
    if (mode !== "follow") turn++;
    mode = "follow";
    moved = true;
    hovered.set(-1);
    put(at);
    cover(at);
    clearTimeout(idle);
    idle = setTimeout(() => land(shift), quiet);
  }
  const ready = () => frame !== null && (mode === "rest" || mode === "follow");
  function wheel(e: WheelEvent) {
    if (mode === "coast") return void stop();
    if (!ready()) return;
    const turned = e.delta.y * (e.deltaMode === "lines" ? 40 : 1);
    // A touchpad's pinch comes as Control and small turns; a notch of a wheel is a large one.
    const pinched = e.modifiers.control && Math.abs(turned) < 40;
    nudge(shiftAround(e.position, Math.exp(-turned * (pinched ? 0.01 : 0.0016))));
  }
  function pinch(e: PinchEvent) {
    if (!ready()) return;
    if (e.phase === "end") {
      if (mode === "follow") land(shift);
    } else nudge(shiftAround(e.position, Math.max(0.1, 1 + e.delta)), 1000);
  }
  function key(e: KeyEvent) {
    if (e.modifiers.control || e.modifiers.alt || e.modifiers.platform) return;
    const step = (x: number, y: number) => ready() && nudge({ ...shift, x: shift.x + x, y: shift.y + y });
    if (e.key === "ArrowLeft") step(48, 0);
    else if (e.key === "ArrowRight") step(-48, 0);
    else if (e.key === "ArrowUp") step(0, 48);
    else if (e.key === "ArrowDown") step(0, -48);
    else if (e.key === "+" || e.key === "=") zoomBy(1.5);
    else if (e.key === "-") zoomBy(1 / 1.5);
    else if (e.key === "0" || e.key === "Escape") choose(-1);
    // What is nearest the middle, which the arrows bring there.
    else if (e.key === "Enter") act(pick(middle(), Infinity));
  }

  // --- What is drawn ---

  const dim = createAnimatedValue(1);
  /** The regions drawn lit: they stay so until the others are back. */
  const lit = signal<ReadonlySet<number> | null>(null);
  const fade = (value: AnimatedValue, to: number) => {
    if (!reduceMotion()) return value.timing(to, { duration: DIM_MS });
    value.set(to);
    return Promise.resolve({ finished: true });
  };
  effect(() => {
    const { regions, chosen } = props;
    const next = chosen < 0 ? null : withInner(regions, (region) => region === regions[chosen]);
    untracked(() => {
      if (next) lit.set(next);
      void fade(dim, next ? UNLIT : 1).then(({ finished }) => finished && !next && !gone && lit.set(null));
    });
  });

  const drawn = computed(() => {
    joined();
    const at = shot();
    if (!at) return null;
    const points = props.points;
    const light = lit();
    return {
      shot: at,
      points,
      edge: tileEdge(points.ids.length, at.scale),
      single: oneByOne(points, at.box, at.scale),
      others: rowsIn(points, at.box, (region) => !light?.has(region)),
      bright: light ? rowsIn(points, at.box, (region) => light.has(region)) : [],
    };
  });
  /** Whether the assets are drawn as pictures, not as squares of their colour. */
  const pictured = () => {
    const now = drawn();
    return Boolean(now?.single) && now!.edge >= SHEET_FROM;
  };
  /** Counts the times sheets came. */
  const came = signal(0);
  let coming: ReturnType<typeof setTimeout> | undefined;
  const shelf = computed(
    () =>
      new Shelf(
        new Sheets(props.points),
        (address) => Image.prefetch(address),
        () => {
          coming ??= setTimeout(() => {
            coming = undefined;
            if (!gone) came.set(came() + 1);
          }, SHEETS_MS);
        },
      ),
  );
  effect(() => {
    const now = drawn();
    const token = mediaToken();
    const sheets = shelf();
    if (!now?.single || now.edge < SHEET_FROM) return sheets.want([], null);
    const { points } = now;
    // What shows comes before what is drawn around it.
    const rows = [...now.bright, ...now.others];
    const { left, top, right, bottom } = now.shot.view;
    const shows = (row: number) => points.x[row]! >= left && points.x[row]! <= right && points.y[row]! >= top && points.y[row]! <= bottom;
    // drawImage of nsh 0.10.1 leaves out an address over 512 characters that was put together with `+`; join makes one string of it.
    sheets.want([...rows.filter(shows), ...rows], token ? (ids) => [assetUrls.thumbnailSheet(ids)].join("") : null);
  });
  /** A place from the frame's corner. */
  const inFrame = (at: Frame, x: number, y: number): Point => ({ x: (x / SIDE) * at.scale - at.x, y: (y / SIDE) * at.scale - at.y });

  function paint(cx: CanvasRenderingContext2D, which: "others" | "bright") {
    const now = drawn();
    if (!now) return;
    const { points, shot: at, edge, single } = now;
    const { x, y, scale: k } = on();
    cx.translate(x, y);
    cx.scale(k, k);
    // Sizes are the screen's at the shot.
    const unit = at.frame.scale / at.scale;
    let fill = -2;
    let alpha = 1;
    const square = (px: number, py: number, wide: number, value: number, solid: number) => {
      if (value !== fill) cx.fillStyle = color((fill = value));
      if (solid !== alpha) cx.globalAlpha = alpha = solid;
      const to = inFrame(at.frame, px, py);
      cx.fillRect(to.x - (wide * unit) / 2, to.y - (wide * unit) / 2, wide * unit, wide * unit);
    };
    if (single) for (const row of now[which]) square(points.x[row]!, points.y[row]!, edge, points.colors[row]!, 1);
    else density(points, now[which], at.box, at.scale, square);
    came();
    if (!single || edge < SHEET_FROM) return;
    const sheets = shelf();
    const wide = edge * unit;
    for (const row of now[which]) {
      const sheet = sheets.of(row);
      if (!sheet) continue;
      const corner = sheets.sheets.corner(row);
      const to = inFrame(at.frame, points.x[row]!, points.y[row]!);
      cx.drawImage(sheet, corner.x, corner.y, PICTURE, PICTURE, to.x - wide / 2, to.y - wide / 2, wide, wide);
    }
  }

  /** An asset drawn as its picture. */
  const spot = (row: number, wide: number) => {
    const { points, shot: at } = drawn()!;
    return { id: points.ids[row]!, ...inFrame(at.frame, points.x[row]!, points.y[row]!), wide, color: color(points.colors[row]!), region: points.regions[row]! };
  };
  type Spot = ReturnType<typeof spot>;
  const pictures = computed<Spot[]>(() => {
    const now = drawn();
    if (!now?.single || now.edge < SHEET_FROM) return [];
    const { points, shot: at, edge } = now;
    const half = (edge / 2 / at.scale) * SIDE;
    const reach = { left: at.view.left - half, top: at.view.top - half, right: at.view.right + half, bottom: at.view.bottom + half };
    const rows = [...now.others, ...now.bright].filter((row) => points.x[row]! >= reach.left && points.x[row]! <= reach.right && points.y[row]! >= reach.top && points.y[row]! <= reach.bottom);
    // Assets that joined the map have no sheet until there are enough of them.
    const own = edge >= PICTURE_FROM && rows.length <= MAX_PICTURES ? rows : rows.filter((row) => shelf().sheets.sheet(row) < 0);
    return own.map((row) => spot(row, (edge * at.frame.scale) / at.scale));
  });
  /** The picture under the pointer, larger. */
  const raised = computed(() => {
    const now = drawn();
    return now && hovered() >= 0 && pictured() ? [spot(hovered(), clamp(now.edge * 1.6, 56, 140))] : [];
  });

  /** The lowest row of the waiting assets, over the foot. */
  const lowest = () => props.foot + 8;
  let shown: ReadonlySet<string> = new Set();
  const names = computed(() => {
    const now = drawn();
    if (!now) return [];
    const { view, frame: from } = now.shot;
    const { regions, totals } = props;
    const placed = placeNames(regions, { totals, counts: countsIn(now.points, regions, view), view, size: size(), foot: Math.max(props.foot, reserved()), shown, covers: !pictured() });
    shown = new Set(placed.map(({ region }) => regions[region]!.id));
    // From the screen back into the frame, so the names move with the map.
    return placed.map((name) => {
      const px = view.left + (name.x / size().width) * (view.right - view.left);
      const py = view.top + (name.y / size().height) * (view.bottom - view.top);
      return { ...name, key: regions[name.region]!.id, at: inFrame(from, px, py) };
    });
  });
  /** The region whose cover or name is under a point of the screen; -1 for none. */
  function nameAt(p: Point): number {
    if (mode !== "rest") return -1;
    const on = ({ x, y, width, cover }: PlacedName) => Math.abs(p.x - x) <= width / 2 && p.y >= y - (cover || NAME_HEIGHT) / 2 && p.y <= y + (cover ? cover / 2 + NAME_HEIGHT : NAME_HEIGHT / 2);
    return names().find(on)?.region ?? -1;
  }

  /** The asset under a point of the screen, by row; -1 for none. */
  function pick(p: Point, within = 0): number {
    const now = drawn();
    if (!now || mode !== "rest") return -1;
    const view = viewOf(shift);
    const k = SIDE / scaleOf(shift);
    const rows = now.bright.length ? [...now.others, ...now.bright] : now.others;
    return nearest(now.points, rows, view.left + p.x * k, view.top + p.y * k, Math.max(now.edge / 2, 10, within) * k);
  }
  /**
   * Opens an asset drawn as its picture, else chooses the subject it is in.
   * Between pictures a press does nothing; beside the squares it lets go of
   * the chosen subject, and so it does on those of a hidden one or of none.
   */
  function act(row: number) {
    if (pictured()) {
      if (row >= 0) props.onOpen(props.points.ids[row]!);
      return;
    }
    const region = row < 0 ? -1 : stepInto(props.regions, props.points.regions[row]!, props.chosen);
    if (region !== props.chosen) props.onChoose(props.regions[region]?.covered ? -1 : region);
  }

  // --- Assets that wait, and those that were just read ---

  const waiting = computed(() => {
    joined();
    const flying = new Set(flights().map(({ asset }) => asset.asset_id));
    const left = props.waiting.assets.filter(({ asset_id }) => !props.points.rows.has(asset_id) && !flying.has(asset_id));
    const places = waitingPlaces(left.length, size(), lowest());
    return { assets: left, places };
  });
  const regionOf = (asset: Arrival) => props.regions.findIndex(({ id }) => id === asset.region_id);
  const place = (points: Points, assets: Arrival[]) => {
    if (!assets.length) return;
    for (const asset of assets) points.put(asset.asset_id, asset.x, asset.y, asset.color, regionOf(asset));
    joined.set(joined() + 1);
    props.onJoined();
  };
  async function welcome(assets: Arrival[]) {
    const points = props.points;
    const fresh = assets.filter(({ asset_id }) => !points.rows.has(asset_id));
    const flying = reduceMotion() || !frame ? [] : fresh.slice(0, MAX_FLIGHTS - flights().length);
    const { places, assets: standing } = waiting();
    const stood = new Map(places.map((at, n) => [standing[n]!.asset_id, at]));
    const foot = { x: size().width / 2, y: size().height - lowest() };
    const added = flying.map((asset) => ({ asset, from: stood.get(asset.asset_id) ?? foot, way: createAnimatedValue(0), ring: createAnimatedValue(0) }));
    const now = new Set(flying);
    place(
      points,
      assets.filter((asset) => !now.has(asset)),
    );
    if (!added.length) return;
    flights.set([...flights(), ...added]);
    await Promise.all(
      added.map(async ({ way, ring }, at) => {
        await way.timing(1, { duration: FLIGHT_MS, delay: at * STAGGER_MS, easing: "easeInOut" });
        await ring.timing(1, { duration: RING_MS, easing: "easeOut" });
      }),
    );
    if (gone || props.points !== points) return;
    // They join the map together: each time some do, it is drawn anew.
    place(points, flying);
    flights.set(flights().filter((flight) => !added.includes(flight)));
  }
  effect(() => {
    const assets = props.arrived;
    if (assets.length) untracked(() => void welcome(assets));
  });
  function paintFlights(cx: CanvasRenderingContext2D) {
    const now = drawn();
    if (!now) return;
    const { x, y, scale: k } = on();
    const accent = token("accent") as string;
    for (const { asset, from, way, ring } of flights()) {
      const at = inFrame(now.shot.frame, asset.x, asset.y);
      const edge = Math.max(now.edge, 4);
      const wide = way.mul(edge - 8).add(8);
      const arc = way.interpolate({ inputRange: [0, 0.25, 0.5, 0.75, 1], outputRange: [0, -0.7 * ARC, -ARC, -0.7 * ARC, 0] });
      const toX = k.mul(at.x).add(x).sub(from.x).mul(way).add(from.x);
      const toY = k.mul(at.y).add(y).sub(from.y).mul(way).add(from.y).add(arc);
      cx.globalAlpha = 1;
      cx.fillStyle = color(asset.color);
      cx.fillRect(toX.sub(wide.mul(0.5)), toY.sub(wide.mul(0.5)), wide, wide);
      cx.globalAlpha = ring.interpolate({ inputRange: [0, 0.01, 1], outputRange: [0, 1, 0] });
      cx.strokeStyle = accent;
      cx.lineWidth = 1.5;
      const spread = ring.mul(8).add(edge + 4);
      cx.strokeRect(toX.sub(spread.mul(0.5)), toY.sub(spread.mul(0.5)), spread, spread);
    }
  }

  // --- Its life ---

  function resized(next: Size) {
    const last = size();
    if ((next.width === last.width && next.height === last.height) || next.width <= 0 || next.height <= 0) return;
    size.set(next);
    if (!frame) {
      const fitted = fitScale(next);
      frame = { scale: fitted, x: (fitted - next.width) / 2, y: (fitted - next.height) / 2 };
      settle(REST);
      return settle(home());
    }
    // The middle stays; a map nobody moved still fits.
    const at = mode === "rest" ? { ...REST, x: (next.width - last.width) / 2, y: (next.height - last.height) / 2 } : shift;
    if (mode === "rest") settle(moved ? bounded(at) : home());
  }
  effect(() => {
    void props.points;
    untracked(() => {
      hovered.set(-1);
      flights.set([]);
      if (frame && mode === "rest") settle(moved ? bounded(shift) : home());
    });
  });
  // By its id: another revision may have the same subject at another index.
  const chosenId = computed(() => props.regions[props.chosen]?.id ?? null);
  effect(() => {
    chosenId();
    untracked(goHome);
  });
  const edge = computed(reserved);
  effect(() => {
    edge();
    untracked(() => !moved && goHome());
  });
  effect(() => () => {
    gone = true;
    clearTimeout(coming);
    turn++;
    clearInterval(follower);
    clearTimeout(idle);
  });

  /** Under the covers the squares step back. */
  const quiet = () => {
    if (pictured() || names().length === 0) return 1;
    return colorScheme() === "dark" ? 0.8 : 0.55;
  };

  return (
    <View class="absolute inset-0 overflow-hidden" onLayout={({ bounds }) => untracked(() => resized(bounds.size))}>
      <View
        role="image"
        accessibilityLabel={props.label}
        testID="subjects-map"
        focusable
        captureKeys={["left", "right", "up", "down"]}
        class={`absolute inset-0 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring ${hovered() >= 0 || named() >= 0 ? "cursor-pointer" : "cursor-grab"}`}
        onKeyDown={key}
        pan={{ x: panX, y: panY }}
        pinch={TOUCH ? { scale: fingers } : undefined}
        onPanStart={() => {
          moved = true;
          hovered.set(-1);
          clearTimeout(idle);
          if (mode === "pinch") return;
          turn++;
          mode = "drag";
          void scale.stop();
          track();
        }}
        onPanEnd={(e) => {
          if (mode === "drag") void coast(e.velocity);
        }}
        onPinchStart={() => {
          moved = true;
          hovered.set(-1);
          clearTimeout(idle);
          turn++;
          mode = "pinch";
          track();
        }}
        onPinchEnd={() => void stopDrag()}
        onPressDown={() => {
          // A hand on a coasting map stops it.
          stopping = mode === "coast";
          if (stopping) void stop();
        }}
        onPress={(e) => {
          // A map on its way has no asset under the press yet.
          if (!e.clickCount || stopping || mode !== "rest") return;
          const name = nameAt(e.position);
          // The chosen subject's own name lies over its pictures.
          if (name >= 0 && !(pictured() && name === props.chosen)) choose(name);
          else act(pick(e.position));
        }}
        onMouseMove={(e) => {
          if (mode !== "rest" || e.pressedButton) return;
          const name = nameAt(e.position);
          named.set(pictured() && name === props.chosen ? -1 : name);
          hovered.set(named() < 0 ? pick(e.position) : -1);
        }}
        onMouseLeave={() => {
          named.set(-1);
          hovered.set(-1);
        }}
        onWheel={wheel}
        onPinch={pinch}
      >
        <View class="pointer-events-none absolute inset-0" style={{ opacity: quiet() }} accessibilityElementsHidden>
          <Canvas class="absolute inset-0" style={{ opacity: dim }} draw={(cx) => paint(cx, "others")} />
          <Canvas class="absolute inset-0" draw={(cx) => paint(cx, "bright")} />
          <View class="absolute inset-0" style={{ translate: [on().x, on().y] }}>
            <View class="absolute inset-0" style={{ scale: on().scale, transformOrigin: "top left" }}>
              <Each of={pictures()} key={({ id }) => id}>
                {(at) => (
                  <Image
                    src={assetUrls.thumbnail(at().id)}
                    class="absolute"
                    style={{ left: at().x - at().wide / 2, top: at().y - at().wide / 2, width: at().wide, height: at().wide, objectFit: "cover", opacity: lit()?.has(at().region) ? 1 : dim }}
                  />
                )}
              </Each>
            </View>
          </View>
        </View>
        <View class="pointer-events-none absolute inset-0" accessibilityElementsHidden>
          <If when={waiting().places.length > 0}>
            <Canvas
              class="absolute inset-0"
              style={{ opacity: 0.75 }}
              draw={(cx) => {
                const { places, assets } = waiting();
                places.forEach(({ x, y }, at) => {
                  cx.fillStyle = color(assets[at]!.color);
                  cx.fillRect(x - 4, y - 4, 8, 8);
                });
              }}
            />
          </If>
          <If when={flights().length > 0}>
            <Canvas class="absolute inset-0" draw={paintFlights} />
          </If>
          <Each of={raised()} key={({ id }) => id}>
            {(at) => (
              <View
                class="absolute overflow-hidden rounded-sm border-2 border-bg-raised"
                style={{
                  left: -at().wide / 2,
                  top: -at().wide / 2,
                  width: at().wide,
                  height: at().wide,
                  backgroundColor: at().color,
                  translate: [on().scale.mul(at().x).add(on().x), on().scale.mul(at().y).add(on().y)],
                }}
              >
                <Image src={assetUrls.thumbnail(at().id)} style={{ width: "100%", height: "100%", objectFit: "cover" }} />
              </View>
            )}
          </Each>
          <Each of={names()} key={({ key }) => key}>
            {(name) => (
              <View
                class="absolute items-center"
                style={{
                  left: -name().width / 2,
                  top: -(name().cover || NAME_HEIGHT) / 2,
                  width: name().width,
                  opacity: !lit() || lit()!.has(name().region) ? 1 : 0.25,
                  translate: [on().scale.mul(name().at.x).add(on().x), on().scale.mul(name().at.y).add(on().y)],
                }}
              >
                <If when={name().cover > 0}>
                  <View
                    testID="subject-cover"
                    class={`overflow-hidden rounded-md border-2 bg-bg-sunken ${name().region === props.chosen ? "border-accent" : "border-bg-raised"}`}
                    style={{ width: name().cover, height: name().cover }}
                  >
                    <Image src={assetUrls.thumbnail(props.points.ids[props.covers[name().region]!]!)} style={{ width: "100%", height: "100%", objectFit: "cover" }} />
                  </View>
                </If>
                <View class="flex-row items-center justify-center" style={{ height: NAME_HEIGHT }}>
                  <View class="flex-row items-center gap-1 rounded-sm bg-bg-raised/80 px-1.5 py-0.5">
                    <If when={name().name}>
                      <Text class="text-xs font-medium text-fg">{name().name}</Text>
                    </If>
                    <Text class="text-xs tabular-nums text-fg-muted">{name().count}</Text>
                  </View>
                </View>
              </View>
            )}
          </Each>
        </View>
      </View>
      <View class="absolute right-3 top-3 rounded-md border border-border bg-bg-raised">
        <IconButton size="sm" label={t("collections.places.zoomIn")} icon={<Icon name="lucide/plus" />} onPress={() => zoomBy(2)} />
        <IconButton size="sm" label={t("collections.places.zoomOut")} icon={<Icon name="lucide/minus" />} onPress={() => zoomBy(0.5)} />
        <IconButton size="sm" label={t("subjects.map.fit")} icon={<Icon name="lucide/maximize-2" />} onPress={() => choose(-1)} />
      </View>
    </View>
  );
}
