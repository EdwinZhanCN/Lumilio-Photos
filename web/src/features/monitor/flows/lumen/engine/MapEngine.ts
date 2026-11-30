import type {
  LumenMapAsset,
  LumenMapData,
  LumenRegion,
  LumenWaitingAsset,
} from "../../../model/lumenMap";
import { emptyScene, type MapRenderer, type MapScene, type SceneTile } from "../render/scene";
import { ArrivalScheduler, flightPose, RING_MS, type ArrivalOptions } from "./arrivals";
import { labelCandidates, selectLabels, visibleCountsByRegion, type PlacedLabel } from "./labels";
import {
  levelOfDetail,
  MAX_TILE_PX,
  selectVisible,
  tilePixels,
  tileWorldSize,
  type LevelOfDetail,
} from "./lod";
import { placedNeighbours } from "./neighbours";
import { QuadTree, type PointStore } from "./quadtree";
import { Tween } from "./tween";
import { layoutWaiting, MAX_WAITING_POINTS } from "./waiting";
import {
  fitViewport,
  panBy,
  resizeViewport,
  screenToWorld,
  visibleWorldRect,
  worldToScreen,
  zoomAt,
  zoomLimits,
  type Viewport,
  type ZoomLimits,
} from "./viewport";

/** Assets that are not in the focused subject are drawn this faint. */
const FOCUS_DIM_ALPHA = 0.14;
/** Assets that are not the hovered asset or its neighbours are drawn this faint. */
const HOVER_DIM_ALPHA = 0.4;
const LABEL_ALPHA = 0.78;
const LABEL_DIM_ALPHA = 0.2;
/** Neighbours of a landing asset shift by up to this many tile widths, then settle. */
const NUDGE_TILES = 0.35;
const NUDGE_DECAY_MS = 140;

export interface MapEngineOptions {
  renderer: MapRenderer;
  reducedMotion: boolean;
  /** The line over the waiting points, e.g. "Not yet understood 29". */
  waitingLabel: (count: number) => string;
  onHover?: (assetId: string | null) => void;
  onSelect?: (assetId: string | null) => void;
  arrivals?: ArrivalOptions;
  /** Injectable for tests. */
  clock?: () => number;
  request?: (callback: (time: number) => void) => number;
  cancel?: (handle: number) => void;
}

function parseHex(color: string): [number, number, number] {
  const hex = color.startsWith("#") ? color.slice(1) : color;
  const value = Number.parseInt(hex.length === 3 ? hex.replace(/./g, "$&$&") : hex, 16);
  if (!Number.isFinite(value)) return [128, 128, 128];
  return [(value >> 16) & 255, (value >> 8) & 255, value & 255];
}

function clampCoordinate(value: number): number {
  return Math.min(1.5, Math.max(-0.5, Number.isFinite(value) ? value : 0.5));
}

function emptyStore(): PointStore {
  return { xs: [], ys: [], rs: [], gs: [], bs: [] };
}

export interface EngineStats {
  placed: number;
  waiting: number;
  inFlight: number;
  level: LevelOfDetail;
  tilePx: number;
}

/**
 * The map's brain: positions, the camera, focus, hover and selection, arrivals,
 * names. It turns all of that into a `MapScene` and hands it to a renderer.
 * It draws only while something is changing: every input asks for one frame,
 * and a frame asks for the next only while a tween, a flight, a ring or a
 * nudge is still moving.
 */
export class MapEngine {
  private readonly renderer: MapRenderer;
  private readonly options: MapEngineOptions;
  private readonly clock: () => number;
  private readonly request: (callback: (time: number) => void) => number;
  private readonly cancelFrame: (handle: number) => void;

  private data: LumenMapData | null = null;
  private unsubscribe: (() => void) | null = null;
  private store: PointStore = emptyStore();
  private ids: string[] = [];
  private assetsByIndex: LumenMapAsset[] = [];
  private indexById = new Map<string, number>();
  private regionOf: number[] = [];
  private tree = new QuadTree(this.store);

  private regions: readonly LumenRegion[] = [];
  private regionIds: string[] = [];
  private regionIndex = new Map<string, number>();
  private regionParent: number[] = [];

  private waiting: readonly LumenWaitingAsset[] = [];
  private slots = new Map<string, { x: number; y: number }>();
  private departed = new Set<string>();
  private pendingArrivals = new Map<string, LumenMapAsset>();
  private scheduler: ArrivalScheduler;
  private rings = new Map<number, number>();
  private nudges = new Map<number, { dx: number; dy: number; t0: number }>();

  private focusRegions: ReadonlySet<string> | null = null;
  private focusMask: boolean[] | null = null;
  private focusAssets: number[] = [];
  private readonly focusDim = new Tween(0, 180);

  private hover = -1;
  private hoverNeighbours: number[] = [];
  private selected = -1;

  private viewport: Viewport = fitViewport(1, 1);
  private limits: ZoomLimits = { min: 1, max: 8 };
  private tileWorld = tileWorldSize(0);
  private frame = 0;
  private revision = 0;
  private labelCache: { revision: number; labels: PlacedLabel[] } | null = null;
  private shownLabels = new Set<string>();
  private lastScene: MapScene = emptyScene();
  private lastStats: EngineStats = {
    placed: 0,
    waiting: 0,
    inFlight: 0,
    level: "thumbnails",
    tilePx: 0,
  };
  private disposed = false;

  constructor(options: MapEngineOptions) {
    this.options = options;
    this.renderer = options.renderer;
    this.clock = options.clock ?? (() => performance.now());
    this.request = options.request ?? ((callback) => requestAnimationFrame(callback));
    this.cancelFrame = options.cancel ?? ((handle) => cancelAnimationFrame(handle));
    this.scheduler = new ArrivalScheduler({
      reducedMotion: options.reducedMotion,
      ...options.arrivals,
    });
  }

  // Data ---------------------------------------------------------------------

  /** Replace the map. `null` is the unavailable state: nothing is drawn. */
  setData(data: LumenMapData | null, regions: readonly LumenRegion[] = []): void {
    this.unsubscribe?.();
    this.unsubscribe = null;
    this.data = data;
    this.store = emptyStore();
    this.ids = [];
    this.assetsByIndex = [];
    this.indexById = new Map();
    this.regionOf = [];
    this.tree = new QuadTree(this.store);
    this.rings.clear();
    this.nudges.clear();
    this.departed.clear();
    this.pendingArrivals.clear();
    this.scheduler.clear();
    this.hover = -1;
    this.hoverNeighbours = [];
    this.selected = -1;

    this.indexRegions(regions);
    this.waiting = data?.waiting ?? [];

    for (const asset of data?.assets ?? []) this.place(asset);
    this.tileWorld = tileWorldSize(this.ids.length + this.waiting.length);
    this.limits = zoomLimits(
      this.viewport.width,
      this.viewport.height,
      this.tileWorld,
      MAX_TILE_PX,
    );
    this.viewport = fitViewport(this.viewport.width, this.viewport.height);
    this.layoutWaitingPoints();
    this.applyFocus();
    this.touch();

    if (data) {
      this.unsubscribe = data.arrivals.subscribe((arrived) => this.arrive(arrived));
    }
    this.requestDraw();
  }

  private indexRegions(regions: readonly LumenRegion[]): void {
    this.regions = regions;
    this.regionIds = regions.map((region) => region.id);
    this.regionIndex = new Map(this.regionIds.map((id, index) => [id, index]));
    this.regionParent = regions.map((region) =>
      region.parentId ? (this.regionIndex.get(region.parentId) ?? -1) : -1,
    );
  }

  /** Names or hidden flags changed: the assets stay where they are. */
  setRegions(regions: readonly LumenRegion[]): void {
    this.indexRegions(regions);
    this.regionOf = this.assetsByIndex.map((asset) =>
      asset.regionId ? (this.regionIndex.get(asset.regionId) ?? -1) : -1,
    );
    this.applyFocus();
    this.touch();
    this.requestDraw();
  }

  /** An asset on the map, wherever it came from (the first load or an arrival). */
  assetById(id: string): LumenMapAsset | undefined {
    const index = this.indexById.get(id);
    return index === undefined ? undefined : this.assetsByIndex[index];
  }

  private place(asset: LumenMapAsset): number {
    const [r, g, b] = parseHex(asset.color);
    const index = this.ids.length;
    this.store.xs.push(clampCoordinate(asset.x));
    this.store.ys.push(clampCoordinate(asset.y));
    this.store.rs.push(r);
    this.store.gs.push(g);
    this.store.bs.push(b);
    this.ids.push(asset.id);
    this.assetsByIndex.push(asset);
    this.indexById.set(asset.id, index);
    this.regionOf.push(asset.regionId ? (this.regionIndex.get(asset.regionId) ?? -1) : -1);
    this.tree.insert(index);
    if (this.focusMask) this.addToFocus(index);
    return index;
  }

  private addToFocus(index: number): void {
    const region = this.regionOf[index];
    if (this.focusMask && region >= 0 && this.focusMask[region]) this.focusAssets.push(index);
  }

  private arrive(arrived: readonly LumenMapAsset[]): void {
    if (this.disposed) return;
    const now = this.clock();
    const fresh = arrived.filter(
      (asset) => !this.indexById.has(asset.id) && !this.pendingArrivals.has(asset.id),
    );
    for (const asset of fresh) this.pendingArrivals.set(asset.id, asset);
    const { instant } = this.scheduler.enqueue(
      fresh.map((asset) => asset.id),
      now,
    );
    for (const id of instant) {
      const asset = this.pendingArrivals.get(id);
      if (asset) this.land(asset, now, false);
    }
    this.requestDraw();
  }

  private land(asset: LumenMapAsset, now: number, celebrate: boolean): void {
    this.pendingArrivals.delete(asset.id);
    this.departed.add(asset.id);
    if (this.indexById.has(asset.id)) return;
    const index = this.place(asset);
    this.touch();
    if (!celebrate || this.options.reducedMotion) return;
    this.rings.set(index, now);
    // Its neighbours shift to make room, then settle.
    const x = this.store.xs[index];
    const y = this.store.ys[index];
    const reach = this.tileWorld * 2.2;
    this.tree.query({ minX: x - reach, minY: y - reach, maxX: x + reach, maxY: y + reach }, (other) => {
      if (other === index) return;
      const dx = this.store.xs[other] - x;
      const dy = this.store.ys[other] - y;
      const d = Math.hypot(dx, dy);
      if (d === 0 || d >= reach) return;
      const push = ((reach - d) / reach) * this.tileWorld * NUDGE_TILES;
      this.nudges.set(other, { dx: (dx / d) * push, dy: (dy / d) * push, t0: now });
    });
  }

  // Camera -------------------------------------------------------------------

  resize(width: number, height: number, dpr: number): void {
    if (width < 1 || height < 1) return;
    const first = this.viewport.width === 1 && this.viewport.height === 1;
    this.viewport = first
      ? fitViewport(width, height)
      : resizeViewport(this.viewport, width, height);
    this.limits = zoomLimits(width, height, this.tileWorld, MAX_TILE_PX);
    this.renderer.resize(width, height, dpr);
    this.layoutWaitingPoints();
    this.touch();
    this.requestDraw();
  }

  pan(dx: number, dy: number): void {
    this.viewport = panBy(this.viewport, dx, dy);
    this.touch();
    this.requestDraw();
  }

  zoom(factor: number, sx: number, sy: number): void {
    const next = zoomAt(this.viewport, sx, sy, factor, this.limits);
    if (next === this.viewport) return;
    this.viewport = next;
    this.touch();
    this.requestDraw();
  }

  resetView(): void {
    this.viewport = fitViewport(this.viewport.width, this.viewport.height);
    this.touch();
    this.requestDraw();
  }

  get camera(): Readonly<Viewport> {
    return this.viewport;
  }

  // Focus, hover, selection --------------------------------------------------

  /** Light these regions (and their descendants) and dim the rest; `null` clears. */
  setFocus(regionIds: ReadonlySet<string> | null): void {
    this.focusRegions = regionIds && regionIds.size > 0 ? regionIds : null;
    this.applyFocus();
    if (this.options.reducedMotion) this.focusDim.snap(this.focusRegions ? 1 : 0);
    else this.focusDim.setTarget(this.focusRegions ? 1 : 0, this.clock());
    this.requestDraw();
  }

  private applyFocus(): void {
    if (!this.focusRegions) {
      this.focusMask = null;
      this.focusAssets = [];
      return;
    }
    const mask = this.regionIds.map((id) => this.focusRegions!.has(id));
    this.focusMask = mask;
    this.focusAssets = [];
    for (let i = 0; i < this.ids.length; i += 1) this.addToFocus(i);
  }

  private inFocus(index: number): boolean {
    if (!this.focusMask) return true;
    const region = this.regionOf[index];
    return region >= 0 && this.focusMask[region];
  }

  setHover(sx: number | null, sy: number | null): void {
    const next = sx === null || sy === null ? -1 : this.pick(sx, sy);
    if (next === this.hover) return;
    this.hover = next;
    this.hoverNeighbours =
      next < 0 || !this.data
        ? []
        : placedNeighbours(this.data.neighbours(this.ids[next]), this.indexById, next);
    this.options.onHover?.(next < 0 ? null : this.ids[next]);
    this.requestDraw();
  }

  /** The placed asset under a screen point, or -1. Nothing is picked from a density view. */
  pick(sx: number, sy: number): number {
    const tilePx = tilePixels(this.tileWorld, this.viewport.scale);
    if (levelOfDetail(tilePx) === "density") return -1;
    const world = screenToWorld(this.viewport, sx, sy);
    const radius = Math.max(tilePx / 2, 10) / this.viewport.scale;
    return this.tree.nearest(world.x, world.y, radius, (index) => this.inFocus(index));
  }

  click(sx: number, sy: number): void {
    this.selectIndex(this.pick(sx, sy));
  }

  setSelected(assetId: string | null): void {
    const index = assetId ? (this.indexById.get(assetId) ?? -1) : -1;
    if (index === this.selected) return;
    this.selected = index;
    this.requestDraw();
  }

  private selectIndex(index: number): void {
    this.selected = index;
    this.options.onSelect?.(index < 0 ? null : this.ids[index]);
    this.requestDraw();
  }

  // Frames -------------------------------------------------------------------

  requestDraw(): void {
    if (this.disposed || this.frame) return;
    this.frame = this.request((time) => {
      this.frame = 0;
      this.drawFrame(time);
    });
  }

  private drawFrame(now: number): void {
    if (this.disposed) return;
    const { scene, animating } = this.buildScene(now);
    this.renderer.draw(scene);
    if (animating) this.requestDraw();
  }

  /** Invalidates the cached names when the camera or the set of assets changes. */
  private touch(): void {
    this.revision += 1;
  }

  get scene(): MapScene {
    return this.lastScene;
  }

  get stats(): EngineStats {
    return this.lastStats;
  }

  /** The nearest the label pass needs: names for the current camera, cached per revision. */
  private currentLabels(): PlacedLabel[] {
    if (this.labelCache?.revision === this.revision) return this.labelCache.labels;
    const counts = visibleCountsByRegion(
      this.store.xs,
      this.store.ys,
      this.regionOf,
      this.regionIds,
      this.regionParent,
      this.viewport,
    );
    const labels = selectLabels(
      labelCandidates(this.regions, this.viewport, counts),
      this.viewport,
      { previous: this.shownLabels },
    );
    this.shownLabels = new Set(labels.map((label) => label.id));
    this.labelCache = { revision: this.revision, labels };
    return labels;
  }

  private layoutWaitingPoints(): void {
    const { width, height } = this.viewport;
    const points = layoutWaiting(
      Math.min(this.waiting.length, MAX_WAITING_POINTS),
      width,
      height,
    );
    this.slots = new Map(points.map((point) => [this.waiting[point.index].id, point]));
  }

  /** Build the frame for `now`. Public so tests can read what would be drawn. */
  buildScene(now: number): { scene: MapScene; animating: boolean } {
    const scene = emptyScene();
    const vp = this.viewport;
    const tilePx = tilePixels(this.tileWorld, vp.scale);

    // Arrivals: flights that began leave their waiting point; landed ones join the map.
    const step = this.scheduler.step(now);
    for (const flight of step.flying) this.departed.add(flight.id);
    for (const id of step.landed) {
      const asset = this.pendingArrivals.get(id);
      if (asset) this.land(asset, now, true);
    }

    const focusDim = this.focusDim.valueAt(now);
    const focusAlpha = (index: number): number =>
      this.inFocus(index) ? 1 : 1 - focusDim * (1 - FOCUS_DIM_ALPHA);
    const related = new Set<number>(this.hover >= 0 ? [this.hover, ...this.hoverNeighbours] : []);
    const hoverAlpha = (index: number): number =>
      this.hover >= 0 && !related.has(index) ? HOVER_DIM_ALPHA : 1;

    const position = (index: number): { x: number; y: number } => {
      let x = this.store.xs[index];
      let y = this.store.ys[index];
      const nudge = this.nudges.get(index);
      if (nudge) {
        const k = Math.exp(-(now - nudge.t0) / NUDGE_DECAY_MS);
        x += nudge.dx * k;
        y += nudge.dy * k;
      }
      return worldToScreen(vp, x, y);
    };

    const tile = (index: number, size: number, alpha: number, picture: number): SceneTile => {
      const at = position(index);
      const asset = this.assetsByIndex[index];
      return {
        id: asset.id,
        x: at.x,
        y: at.y,
        size,
        color: asset.color,
        thumbnail: asset.thumbnail,
        alpha,
        picture,
      };
    };

    // The map itself, by level of detail.
    const visible = selectVisible(this.tree, vp, this.tileWorld);
    const dimDensity = this.focusMask ? 1 - focusDim * (1 - FOCUS_DIM_ALPHA) : 1;
    for (const cell of visible.cells) {
      const at = worldToScreen(vp, cell.x + cell.size / 2, cell.y + cell.size / 2);
      scene.cells.push({
        x: at.x,
        y: at.y,
        size: Math.max(2, cell.size * vp.scale + 0.5),
        color: `rgb(${Math.round(cell.r)},${Math.round(cell.g)},${Math.round(cell.b)})`,
        alpha: Math.min(1, 0.3 + 0.2 * Math.log2(cell.count + 1)) * dimDensity,
      });
    }
    if (visible.level === "density") {
      const speck = Math.max(2, tilePx);
      const every = Math.max(1, Math.ceil(visible.items.length / 6000));
      for (let k = 0; k < visible.items.length; k += every) {
        const index = visible.items[k];
        const at = position(index);
        scene.cells.push({
          x: at.x,
          y: at.y,
          size: speck,
          color: this.assetsByIndex[index].color,
          alpha: 0.9 * (this.focusMask && !this.inFocus(index) ? dimDensity : 1),
        });
      }
      if (this.focusMask) {
        // The lit subject stays crisp while the density behind it dims.
        const every = Math.max(1, Math.ceil(this.focusAssets.length / 6000));
        for (let k = 0; k < this.focusAssets.length; k += every) {
          const index = this.focusAssets[k];
          const at = position(index);
          if (at.x < -4 || at.y < -4 || at.x > vp.width + 4 || at.y > vp.height + 4) continue;
          scene.cells.push({
            x: at.x,
            y: at.y,
            size: Math.max(2.5, tilePx),
            color: this.assetsByIndex[index].color,
            alpha: 1,
          });
        }
      }
    } else {
      const showPicture = visible.level === "thumbnails" ? 1 : 0;
      for (const index of visible.items) {
        if (index === this.hover || index === this.selected) continue;
        if (this.hover >= 0 && this.hoverNeighbours.includes(index)) continue;
        scene.tiles.push(tile(index, tilePx, focusAlpha(index) * hoverAlpha(index), showPicture));
      }
    }

    // Hover: the asset enlarged, lines to its neighbours, the neighbours enlarged.
    if (this.hover >= 0 && visible.level !== "density") {
      const at = position(this.hover);
      const neighbourSize = Math.min(80, Math.max(28, tilePx * 1.25));
      for (const index of this.hoverNeighbours) {
        const to = position(index);
        scene.links.push({ x1: at.x, y1: at.y, x2: to.x, y2: to.y });
        scene.neighbours.push(tile(index, neighbourSize, 1, 1));
      }
      scene.hover = tile(this.hover, Math.min(120, Math.max(56, tilePx * 2)), 1, 1);
    }
    if (this.selected >= 0 && this.selected !== this.hover) {
      scene.selected = tile(this.selected, Math.min(120, Math.max(44, tilePx * 1.4)), 1, 1);
    } else if (this.selected >= 0 && scene.hover) {
      scene.selected = scene.hover;
    }

    // Waiting points, and the assets in flight.
    const waitingLeft = this.waiting.filter((asset) => !this.departed.has(asset.id));
    let topRow = Infinity;
    for (const asset of waitingLeft) {
      const slot = this.slots.get(asset.id);
      if (!slot) continue;
      topRow = Math.min(topRow, slot.y);
      scene.waiting.push({
        x: slot.x,
        y: slot.y,
        color: asset.color,
        alpha: 0.75 * (this.focusMask ? 1 - focusDim * (1 - FOCUS_DIM_ALPHA) * 0.75 : 1),
      });
    }
    if (waitingLeft.length > 0 && Number.isFinite(topRow)) {
      scene.waitingLabel = {
        text: this.options.waitingLabel(waitingLeft.length),
        x: 16,
        y: topRow - 22,
      };
    }
    const home = { x: vp.width / 2, y: vp.height - 72 };
    for (const flight of step.flying) {
      const asset = this.pendingArrivals.get(flight.id);
      if (!asset) continue;
      const x = clampCoordinate(asset.x);
      const y = clampCoordinate(asset.y);
      const to = worldToScreen(vp, x, y);
      if (this.options.reducedMotion) {
        scene.flights.push({
          id: asset.id,
          x: to.x,
          y: to.y,
          size: tilePx,
          color: asset.color,
          thumbnail: asset.thumbnail,
          alpha: flight.progress,
          picture: 1,
        });
        continue;
      }
      const from = this.slots.get(asset.id) ?? home;
      const pose = flightPose(from, to, flight.progress);
      scene.flights.push({
        id: asset.id,
        x: pose.x,
        y: pose.y,
        size: 8 + (Math.max(tilePx, 8) - 8) * pose.size,
        color: asset.color,
        thumbnail: asset.thumbnail,
        alpha: 1,
        picture: pose.picture,
      });
    }

    // Landing rings, and the nudges that are still settling.
    let ringsActive = false;
    for (const [index, start] of this.rings) {
      const progress = (now - start) / RING_MS;
      if (progress >= 1) {
        this.rings.delete(index);
        continue;
      }
      ringsActive = true;
      const at = position(index);
      scene.rings.push({ x: at.x, y: at.y, size: tilePx, progress: Math.max(0, progress) });
    }
    let nudgesActive = false;
    for (const [index, nudge] of this.nudges) {
      if (now - nudge.t0 > NUDGE_DECAY_MS * 6) this.nudges.delete(index);
      else nudgesActive = true;
    }

    // Names over the regions.
    for (const label of this.currentLabels()) {
      const lit = !this.focusRegions || this.focusRegions.has(label.id);
      scene.labels.push({
        text: label.text,
        x: label.x,
        y: label.y,
        alpha: lit ? (this.focusRegions ? 1 : LABEL_ALPHA) : LABEL_ALPHA - focusDim * (LABEL_ALPHA - LABEL_DIM_ALPHA),
      });
    }

    this.lastScene = scene;
    this.lastStats = {
      placed: this.ids.length,
      waiting: waitingLeft.length,
      inFlight: step.flying.length,
      level: visible.level,
      tilePx,
    };
    const animating =
      step.active || ringsActive || nudgesActive || !this.focusDim.settled(now);
    return { scene, animating };
  }

  /** World rectangle on screen; exposed for tests of culling. */
  visibleRect(): ReturnType<typeof visibleWorldRect> {
    return visibleWorldRect(this.viewport);
  }

  dispose(): void {
    this.disposed = true;
    this.unsubscribe?.();
    this.unsubscribe = null;
    if (this.frame) this.cancelFrame(this.frame);
    this.frame = 0;
    this.renderer.dispose();
  }
}
