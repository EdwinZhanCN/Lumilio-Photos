import { describe, expect, it } from "vite-plus/test";
import { generateFixture } from "../fixture/generateFixture";
import { createFixtureSource } from "../fixture/source";
import { MapEngine } from "../engine/MapEngine";
import { createCanvas2dRenderer } from "./canvas2d";
import { emptyScene } from "./scene";

const canvas2dAvailable = (() => {
  try {
    return document.createElement("canvas").getContext("2d") !== null;
  } catch {
    return false;
  }
})();

function pixel(canvas: HTMLCanvasElement, x: number, y: number): number[] {
  const data = canvas.getContext("2d")!.getImageData(x, y, 1, 1).data;
  return [data[0], data[1], data[2], data[3]];
}

function mounted(width = 200, height = 120) {
  const canvas = document.createElement("canvas");
  canvas.style.width = `${width}px`;
  canvas.style.height = `${height}px`;
  document.body.append(canvas);
  return canvas;
}

describe.skipIf(!canvas2dAvailable)("canvas 2d map renderer", () => {
  it("leaves the canvas transparent so the black surround shows, and paints a tile in its colour", () => {
    const canvas = mounted();
    const renderer = createCanvas2dRenderer(canvas, () => {})!;
    renderer.resize(200, 120, 1);
    renderer.draw(emptyScene());
    expect(pixel(canvas, 100, 60)[3]).toBe(0);

    renderer.draw({
      ...emptyScene(),
      tiles: [
        {
          id: "a",
          x: 100,
          y: 60,
          size: 20,
          color: "#ff0000",
          thumbnail: null,
          alpha: 1,
          picture: 0,
        },
      ],
    });
    expect(pixel(canvas, 100, 60)).toEqual([255, 0, 0, 255]);
    expect(pixel(canvas, 10, 10)[3]).toBe(0);
    renderer.dispose();
    canvas.remove();
  });

  it("draws a faint tile fainter, and a waiting point as a small square of its own colour", () => {
    const canvas = mounted();
    const renderer = createCanvas2dRenderer(canvas, () => {})!;
    renderer.resize(200, 120, 1);
    renderer.draw({
      ...emptyScene(),
      tiles: [
        {
          id: "a",
          x: 60,
          y: 60,
          size: 20,
          color: "#00ff00",
          thumbnail: null,
          alpha: 0.2,
          picture: 0,
        },
      ],
      waiting: [{ x: 150, y: 100, color: "#0000ff", alpha: 1 }],
    });
    const faint = pixel(canvas, 60, 60);
    expect(faint[3]).toBeGreaterThan(20);
    expect(faint[3]).toBeLessThan(120);
    expect(pixel(canvas, 150, 100)).toEqual([0, 0, 255, 255]);
    renderer.dispose();
    canvas.remove();
  });

  it("an engine over it draws a frame for an arrival and then goes quiet", async () => {
    const canvas = mounted(400, 300);
    let draws = 0;
    const real = createCanvas2dRenderer(canvas, () => engine.requestDraw())!;
    const renderer = {
      ...real,
      draw: (scene: Parameters<typeof real.draw>[0]) => {
        draws += 1;
        real.draw(scene);
      },
    };
    const fixture = generateFixture({ total: 60, waiting: 4 });
    const source = createFixtureSource(fixture);
    const engine = new MapEngine({
      renderer,
      reducedMotion: true,
      waitingLabel: (count) => String(count),
    });
    engine.resize(400, 300, 1);
    engine.setData(source.state.data, source.state.regions);
    await new Promise((resolve) => requestAnimationFrame(() => resolve(null)));
    const settledDraws = draws;
    source.release(1);
    await new Promise((resolve) => setTimeout(resolve, 600));
    expect(draws).toBeGreaterThan(settledDraws);
    // Idle again: no frame is drawn when nothing changes.
    const quiet = draws;
    await new Promise((resolve) => setTimeout(resolve, 300));
    expect(draws).toBe(quiet);
    engine.dispose();
    canvas.remove();
  });
});
