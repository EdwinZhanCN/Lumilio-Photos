import { describe, expect, it } from "vite-plus/test";
import type { LumenMapData, LumenMapAsset } from "../../../model/lumenMap";
import { generateFixture } from "../fixture/generateFixture";
import { createFixtureSource } from "../fixture/source";
import { emptyScene, type MapRenderer, type MapScene } from "../render/scene";
import { FLIGHT_MS, RING_MS, STAGGER_MS } from "./arrivals";
import { MapEngine } from "./MapEngine";

/** An engine on a manual clock with a recording renderer: no DOM, no real frames. */
function rig(options: { reducedMotion?: boolean; total?: number; waiting?: number } = {}) {
  const fixture = generateFixture({ total: options.total, waiting: options.waiting });
  const source = createFixtureSource(fixture);
  const scenes: MapScene[] = [];
  const renderer: MapRenderer = {
    resize: () => {},
    draw: (scene) => scenes.push(scene),
    dispose: () => {},
  };
  let now = 0;
  const frames: ((time: number) => void)[] = [];
  const selected: (string | null)[] = [];
  const engine = new MapEngine({
    renderer,
    reducedMotion: options.reducedMotion ?? false,
    waitingLabel: (count) => `waiting ${count}`,
    onSelect: (id) => selected.push(id),
    clock: () => now,
    request: (callback) => frames.push(callback),
    cancel: () => {},
  });
  engine.resize(880, 600, 1);
  engine.setData(source.state.data, source.state.regions);
  const advance = (to: number) => {
    now = to;
    const run = frames.splice(0);
    for (const frame of run) frame(now);
  };
  return { fixture, source, engine, scenes, advance, frames, selected, at: () => now };
}

describe("MapEngine", () => {
  it("shows the understood assets, and the waiting ones along the bottom edge", () => {
    const { engine, fixture } = rig();
    const { scene } = engine.buildScene(0);
    expect(scene.tiles).toHaveLength(fixture.placed.length);
    expect(scene.waiting).toHaveLength(fixture.waiting.length);
    expect(scene.waiting.every((point) => point.y > 600 * 0.8)).toBe(true);
    expect(scene.waitingLabel?.text).toBe(`waiting ${fixture.waiting.length}`);
  });

  it("draws nothing for the unavailable state, and invents nothing", () => {
    const { engine } = rig();
    engine.setData(null);
    const { scene } = engine.buildScene(0);
    expect(scene).toEqual({ ...emptyScene() });
  });

  it("draws only while something is changing", () => {
    const { engine, advance, frames, scenes } = rig();
    engine.requestDraw();
    advance(0);
    expect(scenes).toHaveLength(1);
    // Nothing moves: no further frame is asked for.
    expect(frames).toHaveLength(0);
    advance(1000);
    expect(scenes).toHaveLength(1);
    // A hover is one frame, then quiet again.
    const tile = scenes[0].tiles[0];
    engine.setHover(tile.x, tile.y);
    expect(frames).toHaveLength(1);
    advance(1016);
    expect(frames).toHaveLength(0);
  });

  it("flies an arrival from its waiting point to its place, then lands it with one ring", () => {
    const { engine, source, advance, fixture, frames } = rig();
    const target = fixture.future[0];
    source.release(1);
    expect(frames.length).toBeGreaterThan(0);

    let { scene } = engine.buildScene(0);
    expect(scene.flights).toHaveLength(1);
    expect(scene.flights[0].id).toBe(target.id);
    expect(scene.waiting).toHaveLength(fixture.waiting.length - 1);

    ({ scene } = engine.buildScene(FLIGHT_MS / 2));
    expect(scene.flights[0].picture).toBeGreaterThan(0);
    expect(scene.flights[0].picture).toBeLessThan(1);

    ({ scene } = engine.buildScene(FLIGHT_MS + 1));
    expect(scene.flights).toHaveLength(0);
    expect(scene.tiles.some((tile) => tile.id === target.id)).toBe(true);
    expect(scene.rings).toHaveLength(1);

    const { animating } = engine.buildScene(FLIGHT_MS + RING_MS + 600);
    expect(animating).toBe(false);
    advance(0);
  });

  it("makes room: neighbours of a landing shift, then settle", () => {
    const { engine, source } = rig();
    source.release(1);
    engine.buildScene(0);
    const before = engine.buildScene(FLIGHT_MS - 1).scene.tiles.map((t) => [t.x, t.y]);
    const during = engine.buildScene(FLIGHT_MS + 10).scene.tiles.map((t) => [t.x, t.y]);
    const settled = engine.buildScene(FLIGHT_MS + 1500).scene.tiles.map((t) => [t.x, t.y]);
    const moved = during.filter(
      (p, i) => before[i] && (p[0] !== before[i][0] || p[1] !== before[i][1]),
    );
    expect(moved.length).toBeGreaterThan(0);
    expect(settled).not.toEqual(during);
  });

  it("under reduced motion an arrival is an opacity change in place", () => {
    const { engine, source, fixture } = rig({ reducedMotion: true });
    source.release(1);
    const { scene } = engine.buildScene(60);
    expect(scene.flights).toHaveLength(1);
    expect(scene.flights[0].alpha).toBeGreaterThan(0);
    expect(scene.flights[0].alpha).toBeLessThan(1);
    const place = fixture.future[0];
    const settled = engine.buildScene(1000).scene;
    expect(settled.flights).toHaveLength(0);
    expect(settled.rings).toHaveLength(0);
    expect(settled.tiles.some((tile) => tile.id === place.id)).toBe(true);
  });

  it("staggers a burst rather than moving everything at once", () => {
    const { engine, source } = rig();
    source.release(5);
    const { scene } = engine.buildScene(STAGGER_MS * 2);
    expect(scene.flights.length).toBe(3);
  });

  it("lights a region and dims the rest", () => {
    const { engine, fixture } = rig();
    const region = fixture.regions[0];
    engine.setFocus(new Set([region.id]));
    const { scene } = engine.buildScene(1000);
    const lit = fixture.placed.filter((asset) => asset.regionId === region.id).map((a) => a.id);
    for (const tile of scene.tiles) {
      expect(tile.alpha).toBeLessThan(lit.includes(tile.id) ? 1.01 : 0.2);
      if (lit.includes(tile.id)) expect(tile.alpha).toBe(1);
    }
    engine.setFocus(null);
    expect(engine.buildScene(2000).scene.tiles.every((tile) => tile.alpha === 1)).toBe(true);
  });

  it("hover enlarges an asset and draws lines to its neighbours", () => {
    const { engine, fixture } = rig();
    const asset = fixture.placed[0];
    const { scene: rest } = engine.buildScene(0);
    const tile = rest.tiles.find((candidate) => candidate.id === asset.id)!;
    engine.setHover(tile.x, tile.y);
    const { scene } = engine.buildScene(10);
    expect(scene.hover?.id).toBe(asset.id);
    expect(scene.hover!.size).toBeGreaterThan(tile.size);
    expect(scene.links.length).toBeGreaterThan(0);
    expect(scene.links.length).toBeLessThanOrEqual(5);
    expect(scene.neighbours).toHaveLength(scene.links.length);
    engine.setHover(null, null);
    expect(engine.buildScene(20).scene.hover).toBeNull();
  });

  it("selecting an asset reports it, and clicking empty space clears it", () => {
    const { engine, selected, fixture } = rig();
    const tile = engine.buildScene(0).scene.tiles[0];
    engine.click(tile.x, tile.y);
    expect(selected.at(-1)).not.toBeNull();
    engine.click(1, 1);
    expect(selected.at(-1)).toBeNull();
    engine.setSelected(fixture.placed[3].id);
    expect(engine.buildScene(30).scene.selected?.id).toBe(fixture.placed[3].id);
  });

  it("names regions that clear the thresholds, and renames without moving assets", () => {
    const { engine, fixture } = rig();
    const names = engine.buildScene(0).scene.labels.map((label) => label.text);
    expect(names.length).toBeGreaterThan(0);
    expect(names.length).toBeLessThanOrEqual(9);
    const before = engine.buildScene(1).scene.tiles.map((t) => [t.x, t.y]);
    engine.setRegions(fixture.regions.map((r, i) => (i === 0 ? { ...r, hidden: true } : r)));
    const after = engine.buildScene(2).scene;
    expect(after.labels.map((l) => l.text)).not.toContain(fixture.regions[0].name);
    expect(after.tiles.map((t) => [t.x, t.y])).toEqual(before);
  });

  it("shows only density, not pictures, for a very large collection at rest", () => {
    const total = 20_000;
    const { engine } = rig({ total, waiting: 0 });
    const { scene } = engine.buildScene(0);
    expect(engine.stats.level).toBe("density");
    expect(scene.tiles).toHaveLength(0);
    expect(scene.cells.length).toBeGreaterThan(0);
    expect(scene.cells.length).toBeLessThan(total / 3);
  });

  it("does not pick from a density view", () => {
    const { engine } = rig({ total: 20_000, waiting: 0 });
    engine.buildScene(0);
    expect(engine.pick(440, 300)).toBe(-1);
  });
});

// Keep the type import used in the rig's signature.
export type { LumenMapAsset, LumenMapData };
