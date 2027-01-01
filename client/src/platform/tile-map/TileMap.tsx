// The map outside the web: nsh's own views, no browser engine. Tiles are
// <Image>s in one layer per zoom level, photographs are pressable views over
// them, and the platform moves both: `panX`, `panY` and `scale` are animated
// values a drag, its coasting and a zoom drive without asking JS.
//
// A `frame` says which world pixel sits at the map's top left corner while
// those values rest at 0, 0, 1. Every move ends by making a new frame of
// where it stopped (settle), at a whole zoom as on the web, and only then are
// the photographs clustered again and the viewport reported. The numbers near
// the screen thus stay small, which the values' 32-bit floats need.
//
// The web's map is Leaflet (host/src/map.js); tiles.ts, projection.ts and
// shared.ts keep the two alike.
import { computed, createAnimatedValue, effect, Image, openUrl, platform, reduceMotion, signal, Text, untracked, View, type PinchEvent, type Signal, type WheelEvent } from "nsh";
import { t } from "nsh/i18n";
import { Icon, IconButton, LabelText, Pressable, TextLink } from "lumilio-ui";
import Supercluster from "supercluster";
import type { MapBox, MapPhoto, MapRef, MapSelection, MapViewport } from "../map";
import { clamp, fit, mod, project, tilesIn, unproject, wheelLevels, worldSize, type Point, type Size, type TileId } from "./projection";
import { clusterOptions, fromGcj, markerLabel, markerSize, photoBox, startPosition, TILE_SIZE, TILES, toGcj, type Position, type TileRegion } from "./shared";
import { dropTile, loadTile, pruneTiles } from "./tiles";

const ZOOM_MS = 250;
/** Tiles asked for around what shows. */
const RING = 1;
/** A drag let go slower than this (points a second) stops at once. */
const COAST_FROM = 60;
/** What a coasting map keeps of its speed each millisecond: it stops sooner than a list. */
const COAST = 0.996;
const RETRY_MS = 10_000;

type Frame = { zoom: number; x: number; y: number };
/** What the animated values hold. */
type Shift = { x: number; y: number; scale: number };
type Tile = TileId & { key: string; src: Signal<string | null>; state: "loading" | "shown" | "failed"; failedAt: number; request: AbortController | null };
/** One zoom level's tiles, laid out from world pixel `x`, `y` of that level. */
type Level = { z: number; x: number; y: number; tiles: Signal<Tile[]> };
type Marker = { key: string; at: Point; size: number; count: number; thumb: string; label: string; press: () => void };

export type TileMapProps = {
  photos: MapPhoto[];
  view: { lat: number; lng: number; zoom: number } | null;
  center: { lat: number; lng: number; zoom: number } | null;
  single: boolean;
  selectable: boolean;
  selection: MapSelection | null;
  bounds: MapBox | null;
  /** Fixed for the map's life: another region is another map. */
  region: TileRegion;
  dark: boolean;
  labels: { one: string; other: string };
  zoomControl: boolean;
  rounded: boolean;
  testID?: string;
  class?: string;
  accessibilityLabel?: string;
  ref?: (map: MapRef | null) => void;
  onReady?: () => void;
  onViewport?: (viewport: MapViewport) => void;
  onSelect?: (selection: MapSelection | null) => void;
  onOpen?: (id: string) => void;
};

export function TileMap(props: TileMapProps) {
  const region = untracked(() => props.region);
  const source = TILES[region];
  const china = region === "china";
  const toMap = (lat: number, lng: number): Position => (china ? toGcj(lat, lng) : [lat, lng]);
  const fromMap = (at: Position): Position => (china ? fromGcj(at[0], at[1]) : at);

  const panX = createAnimatedValue(0);
  const panY = createAnimatedValue(0);
  const scale = createAnimatedValue(1);
  const size = signal<Size>({ width: 0, height: 0 });
  const frame = signal<Frame | null>(null);
  const levels = signal<Level[]>([]);

  // Where the values are, as far as JS knows: exact at rest and while JS
  // moves them; a drag and what follows it are read back (read, halt).
  let shift: Shift = { x: 0, y: 0, scale: 1 };
  // `drag` and `coast` run in the platform, `zoom` is a timed move JS knows
  // the end of, `follow` is a touchpad's scroll or pinch, moved from JS.
  let mode: "rest" | "drag" | "coast" | "zoom" | "follow" = "rest";
  // Every move takes a number, so what an earlier one awaited does nothing.
  let turn = 0;
  let zoomTarget = 0;
  let follower: ReturnType<typeof setInterval> | undefined;
  let idle: ReturnType<typeof setTimeout> | undefined;
  let gone = false;
  let fitted = false;
  let moved = false;
  let reported: MapViewport | null = null;

  // --- Where the map looks ---

  /** The world pixel, at the frame's zoom, in the middle of the map. */
  const middle = (at: Shift): Point => {
    const f = frame()!;
    const { width, height } = size();
    return { x: f.x + (width / 2 - at.x) / at.scale, y: f.y + (height / 2 - at.y) / at.scale };
  };
  const zoomAt = (at: Shift) => frame()!.zoom + Math.log2(at.scale);
  /** The values that put `center` in the middle at `zoom`. */
  const shiftTo = (center: Position, zoom: number): Shift => {
    const f = frame()!;
    const { width, height } = size();
    const next = 2 ** (zoom - f.zoom);
    const at = project(center, f.zoom);
    // The copy of the world the map is at: the shortest way there.
    at.x += Math.round((middle(shift).x - at.x) / worldSize(f.zoom)) * worldSize(f.zoom);
    return { x: width / 2 - (at.x - f.x) * next, y: height / 2 - (at.y - f.y) * next, scale: next };
  };
  /** The values that zoom to `zoom` with the point `p` of the map staying put. */
  const shiftAround = (p: Point, zoom: number): Shift => {
    const next = 2 ** (zoom - frame()!.zoom);
    const by = next / shift.scale;
    return { x: p.x - (p.x - shift.x) * by, y: p.y - (p.y - shift.y) * by, scale: next };
  };
  const put = (at: Shift) => {
    shift = at;
    panX.set(at.x);
    panY.set(at.y);
    scale.set(at.scale);
  };

  // --- Tiles ---

  const drop = (tile: Tile) => {
    tile.request?.abort();
    const src = tile.src();
    if (src?.startsWith("blob:")) URL.revokeObjectURL(src);
  };
  async function load(tile: Tile) {
    const request = new AbortController();
    tile.request = request;
    tile.state = "loading";
    try {
      const src = await loadTile(region, tile, request.signal);
      if (request.signal.aborted) {
        if (src.startsWith("blob:")) URL.revokeObjectURL(src);
      } else tile.src.set(src);
    } catch {
      if (!request.signal.aborted) finish(tile, "failed");
    }
  }
  function finish(tile: Tile, state: "shown" | "failed") {
    tile.state = state;
    if (state === "failed") {
      tile.failedAt = Date.now();
      const src = tile.src();
      if (src && !src.startsWith("blob:")) void dropTile(src);
      tile.src.set(null);
    }
    retire();
  }
  /** Takes away the level under the current one once its tiles cover what shows; offline, it stays. */
  function retire() {
    const all = levels();
    const current = all.at(-1);
    if (all.length < 2 || !current || current.tiles().some((tile) => tile.state !== "shown")) return;
    for (const level of all.slice(0, -1)) level.tiles().forEach(drop);
    levels.set([current]);
  }
  /** Asks for the tiles the map shows with the values at `at`, at the zoom level nearest to it. */
  function cover(at: Shift) {
    const f = frame();
    if (!f || gone) return;
    const z = clamp(Math.round(zoomAt(at)), 0, source.maxZoom);
    // Tiles of the level per world pixel of the frame.
    const k = 2 ** (z - f.zoom);
    const { width, height } = size();
    const left = (f.x - at.x / at.scale) * k;
    const top = (f.y - at.y / at.scale) * k;
    const box = { left, top, right: left + (width / at.scale) * k, bottom: top + (height / at.scale) * k };
    let level = levels().at(-1);
    if (level?.z !== z) {
      // The last level with something to show keeps it, under the new one, until that covers it.
      const all = levels();
      const kept = all.findLast((old) => old.tiles().some((tile) => tile.state === "shown"));
      for (const old of all) {
        old.tiles().forEach((tile) => (old !== kept || tile.state === "loading") && drop(tile));
        if (old === kept) old.tiles.set(old.tiles().filter((tile) => tile.state === "shown"));
      }
      const back = kept?.z === z;
      level = back ? kept! : { z, x: Math.floor(box.left / TILE_SIZE) * TILE_SIZE, y: Math.floor(box.top / TILE_SIZE) * TILE_SIZE, tiles: signal<Tile[]>([]) };
      levels.set(kept && !back ? [kept, level] : [level]);
    }
    const have = new Map(level.tiles().map((tile) => [tile.key, tile]));
    // One ring more is kept than is asked for, so a tile at the edge does not come and go.
    const keep = new Set(tilesIn(box, z, RING + 1).map((id) => `${id.x}/${id.y}`));
    const next: Tile[] = [];
    let changed = false;
    for (const id of tilesIn(box, z, RING)) {
      const key = `${id.x}/${id.y}`;
      const tile = have.get(key) ?? { ...id, key, src: signal<string | null>(null), state: "loading", failedAt: 0, request: null };
      changed ||= !have.delete(key);
      next.push(tile);
      if (!tile.request || (tile.state === "failed" && Date.now() - tile.failedAt > RETRY_MS)) void load(tile);
    }
    for (const tile of have.values()) {
      if (keep.has(tile.key)) next.push(tile);
      else {
        drop(tile);
        changed = true;
      }
    }
    if (changed) level.tiles.set(next);
    retire();
  }

  // --- Moving ---

  const read = async (): Promise<Shift> => {
    const [x, y, s] = await Promise.all([panX.getValue(), panY.getValue(), scale.getValue()]);
    return { x, y, scale: s };
  };
  /** Stops whatever moves the map, and knows where it stopped. */
  async function halt(): Promise<boolean> {
    if (mode === "rest" || mode === "follow") return true;
    if (mode === "drag") return false;
    const mine = ++turn;
    const [x, y, s] = await Promise.all([panX.stop(), panY.stop(), scale.stop()]);
    if (mine !== turn || gone) return false;
    clearInterval(follower);
    mode = "rest";
    shift = { x: x.value, y: y.value, scale: s.value };
    return true;
  }
  /** While the platform moves the map, the tiles follow a few times a second. */
  function track() {
    clearInterval(follower);
    const mine = turn;
    let last: Shift | null = null;
    follower = setInterval(async () => {
      const at = await read();
      if (mine !== turn) return;
      // The end of a coast is too slow to see, and the photographs wait for it.
      if (mode === "coast" && last && Math.hypot(at.x - last.x, at.y - last.y) < 2) return rest();
      last = at;
      cover(at);
    }, 120);
  }
  /** The end of every move: a new frame where the map is, the photographs clustered for it, and the viewport told. */
  function settle(at: Shift) {
    clearInterval(follower);
    clearTimeout(idle);
    turn++;
    mode = "rest";
    const f = frame()!;
    const zoom = clamp(Math.round(zoomAt(at)), 0, source.maxZoom);
    const { width, height } = size();
    const center = middle(at);
    const k = 2 ** (zoom - f.zoom);
    const world = worldSize(zoom);
    // Past the world's edge the map goes on in the copy within ±180° (Leaflet's worldCopyJump).
    const around = Math.floor((center.x * k) / world);
    zoomTarget = zoom;
    if (around) levels.set(levels().map((level) => recolumn(level, around)));
    frame.set({ zoom, x: Math.round(center.x * k - around * world - width / 2), y: Math.round(center.y * k - height / 2) });
    put({ x: 0, y: 0, scale: 1 });
    cover(shift);
    report();
  }
  /** The same tiles, counted from the copy of the world `around` worlds away. */
  function recolumn(level: Level, around: number): Level {
    for (const tile of level.tiles()) {
      tile.x -= around * 2 ** tile.z;
      tile.key = `${tile.x}/${tile.y}`;
    }
    return { ...level, x: level.x - around * worldSize(level.z) };
  }
  /** A zoom that stopped between two levels goes on to the nearest, as the web's does. */
  function land(p?: Point) {
    const zoom = clamp(Math.round(zoomAt(shift)), 0, source.maxZoom);
    if (Math.abs(zoomAt(shift) - zoom) < 1e-3) settle(shift);
    else void glide(shiftAround(p ?? center(), zoom));
  }
  /** Stops a coasting map where it is. */
  const rest = () => void halt().then((stopped) => stopped && land());
  const center = (): Point => ({ x: size().width / 2, y: size().height / 2 });
  /** Moves to `to` in one timed step; the point a zoom is around stays put, since all three run on one curve. */
  async function glide(to: Shift) {
    clearTimeout(idle);
    if (reduceMotion()) return settle(to);
    const mine = ++turn;
    mode = "zoom";
    zoomTarget = Math.round(zoomAt(to));
    cover(to);
    const timing = { duration: ZOOM_MS, easing: "easeOut" as const };
    await Promise.all([panX.timing(to.x, timing), panY.timing(to.y, timing), scale.timing(to.scale, timing)]);
    if (mine === turn && !gone) settle(to);
  }
  /** Shows `center` at `zoom`: gliding there from nearby, else at once (Leaflet's setView). */
  async function go(center: Position, zoom: number, animate = true) {
    if (!frame() || !(await halt())) return;
    const to = shiftTo(center, zoom);
    const by = to.scale / shift.scale;
    const { width, height } = size();
    // How far the middle travels, on the screen as it is.
    const near = Math.abs((width / 2 - to.x) / by - (width / 2 - shift.x)) < width && Math.abs((height / 2 - to.y) / by - (height / 2 - shift.y)) < height;
    if (animate && near && Math.abs(Math.log2(by)) <= 4) await glide(to);
    else settle(to);
  }
  async function zoomTo(zoom: number, p: Point = center()) {
    if (!frame() || !(await halt())) return;
    const next = clamp(zoom, 0, source.maxZoom);
    if (next !== zoomAt(shift)) await glide(shiftAround(p, next));
    else if (shift.x || shift.y) settle(shift);
  }

  // --- Hands ---

  async function coast(velocity: Point) {
    if (reduceMotion() || Math.hypot(velocity.x, velocity.y) < COAST_FROM) return stopDrag();
    const mine = ++turn;
    mode = "coast";
    track();
    await Promise.all([panX.decay({ velocity: velocity.x, deceleration: COAST }), panY.decay({ velocity: velocity.y, deceleration: COAST })]);
    if (mine === turn) await stopDrag();
  }
  async function stopDrag() {
    const mine = ++turn;
    const at = await read();
    if (mine !== turn || gone) return;
    shift = at;
    land();
  }

  let lines = 0;
  let turning: ReturnType<typeof setTimeout> | undefined;
  /** A move JS makes itself, event by event, until `quiet` ms pass without one. */
  function nudge(at: Shift, quiet: number, p?: Point) {
    if (mode !== "follow") turn++;
    mode = "follow";
    moved = true;
    put(at);
    coverSoon();
    clearTimeout(idle);
    idle = setTimeout(() => land(p), quiet);
  }
  let covering = false;
  function coverSoon() {
    if (covering) return;
    covering = true;
    setTimeout(() => {
      covering = false;
      if (mode === "follow") cover(shift);
    }, 120);
  }
  const pinchBy = (factor: number, p: Point, quiet: number) => nudge(shiftAround(p, clamp(zoomAt(shift) + Math.log2(Math.max(0.1, factor)), 0, source.maxZoom)), quiet, p);

  function wheel(e: WheelEvent) {
    if (!frame() || mode === "drag" || mode === "zoom") return;
    if (mode === "coast") return rest();
    const notches = e.deltaMode === "lines";
    // Windows scrolls three lines a notch, unless its user chose otherwise.
    const turned = e.delta.y / (notches && platform.os === "windows" ? 3 : 1);
    // Windows reports a touchpad's pinch as Control and small wheel turns.
    if (e.modifiers.control && !(notches && Math.abs(turned) >= 1)) return pinchBy(Math.exp((-turned * (notches ? 50 : 1)) / 100), e.position, 180);
    if (!notches) return nudge({ ...shift, x: shift.x - e.delta.x, y: shift.y - e.delta.y }, 140);
    // The notches of one turn count together, as in Leaflet.
    lines += turned;
    clearTimeout(turning);
    turning = setTimeout(() => {
      const by = wheelLevels(lines);
      lines = 0;
      moved = true;
      if (by) void zoomTo(Math.round(zoomAt(shift)) + by, e.position);
    }, 40);
  }
  function pinch(e: PinchEvent) {
    if (!frame() || mode === "drag" || mode === "zoom") return;
    if (mode === "coast") return rest();
    if (e.phase === "end") {
      if (mode === "follow") land(e.position);
    } else pinchBy(1 + e.delta, e.position, 1000);
  }

  // --- Photographs ---

  const byId = computed(() => new Map(props.photos.map((photo) => [photo.id, photo])));
  const index = computed(() =>
    new Supercluster<{ id: string }>(clusterOptions(source)).load(
      props.photos.map((photo) => {
        const [lat, lng] = toMap(photo.lat, photo.lng);
        return { type: "Feature", geometry: { type: "Point", coordinates: [lng, lat] }, properties: { id: photo.id } };
      }),
    ),
  );
  function activate(ids: string[], position: Position) {
    if (!props.selectable) return props.onOpen?.(ids[0]);
    const photos = ids.flatMap((id) => byId().get(id) ?? []);
    const [lat, lng] = fromMap(position);
    props.onSelect?.({ ids, ...photoBox(photos), lat, lng });
  }
  /** Where a position is from the frame's corner, in the copy of the world the map shows. */
  const place = (position: Position, f: Frame): Point => {
    const at = project(position, f.zoom);
    const world = worldSize(f.zoom);
    return { x: at.x - f.x + Math.round((f.x + size().width / 2 - at.x) / world) * world, y: at.y - f.y };
  };
  const markers = computed<Marker[]>(() => {
    const f = frame();
    if (!f || !props.photos.length) return [];
    const one = (photo: MapPhoto): Marker => {
      const position = toMap(photo.lat, photo.lng);
      return {
        key: photo.id,
        at: place(position, f),
        size: markerSize(1, props.single),
        count: 1,
        thumb: photo.thumb,
        label: photo.title || markerLabel(1, props.labels),
        press: () => activate([photo.id], position),
      };
    };
    if (props.single) return props.photos.map(one);
    const { width, height } = size();
    const [north, west] = unproject({ x: f.x, y: f.y }, f.zoom);
    const [south, east] = unproject({ x: f.x + width, y: f.y + height }, f.zoom);
    const found = index()
      .getClusters([west, south, east, north], f.zoom)
      .flatMap((feature): Marker | Marker[] => {
        const { properties } = feature;
        if (!properties.cluster) {
          const photo = byId().get(properties.id);
          return photo ? one(photo) : [];
        }
        const { cluster_id: id, point_count: count } = properties;
        const position: Position = [feature.geometry.coordinates[1], feature.geometry.coordinates[0]];
        const leaf = index().getLeaves(id, 1)[0];
        return {
          // Its first photograph stays its first across moves and most zooms, so the picture does not load again.
          key: leaf.properties.id,
          at: place(position, f),
          size: markerSize(count),
          count,
          thumb: byId().get(leaf.properties.id)?.thumb ?? "",
          label: markerLabel(count, props.labels),
          press: () => {
            // Without selection a cluster zooms into itself.
            if (!props.selectable) void go(position, Math.min(index().getClusterExpansionZoom(id), source.maxZoom));
            else
              activate(
                index()
                  .getLeaves(id, Infinity)
                  .map((point) => point.properties.id),
                position,
              );
          },
        };
      });
    // The further south, the nearer the top.
    return found.sort((a, b) => a.at.y - b.at.y);
  });
  /** The selection sits within a few pixels of the marker and counts as many. */
  const selected = (marker: Marker) => {
    const f = frame();
    const selection = props.selection;
    if (!f || !selection || selection.ids.length !== marker.count) return false;
    const at = place(toMap(selection.lat, selection.lng), f);
    return Math.hypot(at.x - marker.at.x, at.y - marker.at.y) < 8;
  };
  /** `bounds` from the frame's corner, cut to a map's size around the map: a box can be a world wide. */
  const rectangle = computed(() => {
    const f = frame();
    const box = props.bounds;
    if (!f || !box) return null;
    const { width, height } = size();
    const a = place(toMap(box.north, box.west), f);
    const b = project(toMap(box.south, box.east), f.zoom);
    const right = a.x + mod(b.x - project(toMap(box.north, box.west), f.zoom).x, worldSize(f.zoom));
    const left = Math.max(a.x, -width);
    const top = Math.max(a.y, -height);
    return { left, top, width: Math.min(right, 2 * width) - left, height: Math.min(b.y - f.y, 2 * height) - top };
  });

  // --- What the app hears and says ---

  function report() {
    const f = frame()!;
    const { width, height } = size();
    const [north, west] = fromMap(unproject({ x: f.x, y: f.y }, f.zoom));
    const [south, east] = fromMap(unproject({ x: f.x + width, y: f.y + height }, f.zoom));
    const [lat, lng] = fromMap(unproject({ x: f.x + width / 2, y: f.y + height / 2 }, f.zoom));
    const next = { west, south, east, north, lat, lng, zoom: f.zoom };
    const last = reported;
    if (last && last.zoom === next.zoom && (["west", "south", "east", "north"] as const).every((key) => Math.abs(last[key] - next[key]) < 1e-6)) return;
    reported = next;
    props.onViewport?.(next);
  }
  const boxView = (box: MapBox, padding: number, maxZoom: number) => fit(toMap(box.south, box.west), toMap(box.north, box.east), size(), padding, maxZoom);
  /** Fits the first photographs once, unless the app gave a view or a hand moved the map first. */
  function firstFit() {
    if (fitted || moved || props.single || props.view || props.photos.length < 2) return null;
    fitted = true;
    return boxView(photoBox(props.photos), 20, source.maxZoom);
  }
  function start() {
    const first = props.photos[0];
    const at = (view: { lat: number; lng: number; zoom: number }) => ({ center: toMap(view.lat, view.lng), zoom: view.zoom });
    const look =
      firstFit() ??
      (props.single && first
        ? at({ ...first, zoom: 15 })
        : props.view
          ? at(props.view)
          : props.center
            ? at(props.center)
            : props.bounds
              ? boxView(props.bounds, 0, source.maxZoom)
              : props.photos.length === 1
                ? at({ ...first, zoom: 10 })
                : { center: startPosition(region), zoom: 10 });
    const zoom = clamp(Math.round(look.zoom), 0, source.maxZoom);
    const middle = project(look.center, zoom);
    zoomTarget = zoom;
    frame.set({ zoom, x: Math.round(middle.x - size().width / 2), y: Math.round(middle.y - size().height / 2) });
    cover(shift);
    props.onReady?.();
    report();
    setTimeout(() => void pruneTiles(), RETRY_MS);
  }
  async function resized(next: Size) {
    // A map that is hidden has no size. It keeps its last one, so that it looks
    // where it did when it shows again.
    if (next.width <= 0 || next.height <= 0) return;
    const last = size();
    if (next.width === last.width && next.height === last.height) return;
    const f = frame();
    size.set(next);
    if (!f) return untracked(start);
    // The middle stays; a map being moved settles by itself.
    frame.set({ ...f, x: f.x + Math.round((last.width - next.width) / 2), y: f.y + Math.round((last.height - next.height) / 2) });
    cover(shift);
    if (mode === "rest") report();
  }
  effect(() => {
    const photos = props.photos;
    untracked(() => {
      if (!frame()) return;
      // One photograph's map (the viewer's) follows it to the next one.
      if (props.single && photos[0]) return void go(toMap(photos[0].lat, photos[0].lng), frame()!.zoom, false);
      const look = firstFit();
      if (look) void go(look.center, look.zoom, false);
    });
  });
  effect(() => {
    untracked(() =>
      props.ref?.({
        zoomBy(delta) {
          moved = true;
          void zoomTo((mode === "zoom" ? zoomTarget : Math.round(frame() ? zoomAt(shift) : 0)) + delta);
        },
        fitBounds(box) {
          if (!frame()) return;
          moved = true;
          const look = boxView(box, 48, Math.min(17, source.maxZoom));
          void go(look.center, look.zoom);
        },
        setView(lat, lng, zoom) {
          if (!frame()) return;
          moved = true;
          void go(toMap(lat, lng), clamp(Math.round(zoom ?? frame()!.zoom), 0, source.maxZoom));
        },
      }),
    );
    return () => {
      gone = true;
      turn++;
      clearInterval(follower);
      clearTimeout(idle);
      clearTimeout(turning);
      levels().forEach((level) => level.tiles().forEach(drop));
      props.ref?.(null);
    };
  });

  const layer = (level: Level) => {
    const f = frame()!;
    const k = 2 ** (f.zoom - level.z);
    return { translate: [level.x * k - f.x, level.y * k - f.y] as [number, number], scale: k };
  };
  // As the web's map; `filter` is on each tile because macOS filters images, not views.
  const filter = () => (props.dark ? "invert(1) grayscale(1) brightness(0.72) contrast(0.9)" : "grayscale(0.85) contrast(0.95)");
  const zoomBy = (delta: number) => {
    moved = true;
    void zoomTo((mode === "zoom" ? zoomTarget : Math.round(zoomAt(shift))) + delta);
  };

  return (
    <View
      testID={props.testID}
      class={`cursor-grab overflow-hidden bg-bg-sunken ${props.rounded ? "rounded-md" : ""} ${props.class ?? ""}`}
      accessibilityLabel={props.accessibilityLabel}
      onLayout={({ bounds }) => void resized(bounds.size)}
      pan={{ x: panX, y: panY }}
      onPanStart={() => {
        moved = true;
        clearTimeout(idle);
        turn++;
        mode = "drag";
        void scale.stop();
        track();
      }}
      onPanEnd={(e) => void coast(e.velocity)}
      onPressDown={() => {
        // A hand on a coasting map stops it.
        if (mode === "coast") rest();
      }}
      onPress={() => {
        if (props.selectable && props.selection) props.onSelect?.(null);
      }}
      onWheel={wheel}
      onPinch={pinch}
    >
      <If when={frame() !== null}>
        <View class="pointer-events-none absolute inset-0" style={{ translate: [panX, panY] }} accessibilityElementsHidden>
          <View class="absolute inset-0" style={{ scale, transformOrigin: "top left" }}>
            <Each of={levels()} key={(level) => level.z}>
              {(level) => (
                <View class="absolute left-0 top-0" style={{ ...layer(level()), transformOrigin: "top left" }}>
                  <Each of={level().tiles()} key={(tile) => tile}>
                    {(tile) => (
                      <If when={tile().src()}>
                        {(src) => (
                          <Image
                            src={src()}
                            class="absolute"
                            style={{ left: tile().x * TILE_SIZE - level().x, top: tile().y * TILE_SIZE - level().y, width: TILE_SIZE, height: TILE_SIZE, filter: filter() }}
                            onLoad={() => finish(tile(), "shown")}
                            onError={() => finish(tile(), "failed")}
                          />
                        )}
                      </If>
                    )}
                  </Each>
                </View>
              )}
            </Each>
            <If when={rectangle()}>{(box) => <View class="absolute border-accent bg-accent/10" style={{ ...box(), borderWidth: 1.5 }} />}</If>
          </View>
        </View>
        <Each of={markers()} key={(marker) => marker.key}>
          {(marker) => (
            <View class="absolute" style={{ left: -marker().size / 2, top: -marker().size / 2, translate: [scale.mul(marker().at.x).add(panX), scale.mul(marker().at.y).add(panY)] }}>
              <Pressable
                label={marker().label}
                class={`cursor-pointer rounded-sm border ${selected(marker()) ? "border-accent ring-2 ring-accent" : "border-border-strong"}`}
                style={{ width: marker().size, height: marker().size }}
                onPress={() => marker().press()}
              >
                <View class="flex-1 self-stretch overflow-hidden rounded-sm border-2 border-bg bg-bg-sunken">
                  <Image src={marker().thumb} style={{ width: "100%", height: "100%", objectFit: "cover" }} accessibilityElementsHidden />
                </View>
                <If when={marker().count > 1}>
                  <View class="absolute -right-1.5 -top-1.5 h-5 min-w-5 items-center justify-center rounded-sm border border-border-strong bg-bg-raised px-1" accessibilityElementsHidden>
                    <LabelText tone="fg" numeric>
                      {marker().count.toLocaleString()}
                    </LabelText>
                  </View>
                </If>
              </Pressable>
            </View>
          )}
        </Each>
      </If>
      <If when={props.zoomControl}>
        <View class="absolute left-2.5 top-2.5 rounded-md border border-border-strong bg-bg-raised">
          <IconButton size="sm" label={t("collections.places.zoomIn")} icon={<Icon name="lucide/plus" />} onPress={() => zoomBy(1)} />
          <IconButton size="sm" label={t("collections.places.zoomOut")} icon={<Icon name="lucide/minus" />} onPress={() => zoomBy(-1)} />
        </View>
      </If>
      <View class="absolute bottom-0 right-0 flex-row bg-bg/90 px-1.5">
        <Text class="text-xs text-fg-subtle">{"© "}</Text>
        <TextLink size="xs" tone="fg" label={source.attribution.name} onPress={() => void openUrl(source.attribution.href)} />
        <Text class="text-xs text-fg-subtle">{source.attribution.suffix}</Text>
      </View>
    </View>
  );
}
