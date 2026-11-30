import { describe, expect, it } from "vite-plus/test";
import {
  fitViewport,
  panBy,
  resizeViewport,
  screenToWorld,
  visibleWorldRect,
  worldToScreen,
  zoomAt,
  zoomLimits,
} from "./viewport";

describe("viewport", () => {
  it("maps between world and screen and back", () => {
    const view = fitViewport(880, 600);
    const at = worldToScreen(view, 0.3, 0.8);
    const back = screenToWorld(view, at.x, at.y);
    expect(back.x).toBeCloseTo(0.3);
    expect(back.y).toBeCloseTo(0.8);
  });

  it("fits the whole map at rest", () => {
    const rect = visibleWorldRect(fitViewport(880, 600));
    expect(rect.minY).toBeLessThan(0);
    expect(rect.maxY).toBeGreaterThan(1);
  });

  it("keeps the world point under the pointer where it is while zooming", () => {
    const view = fitViewport(880, 600);
    const limits = zoomLimits(880, 600, 0.05, 220);
    const before = screenToWorld(view, 200, 150);
    const zoomed = zoomAt(view, 200, 150, 2.5, limits);
    expect(zoomed.scale).toBeCloseTo(view.scale * 2.5);
    const after = screenToWorld(zoomed, 200, 150);
    expect(after.x).toBeCloseTo(before.x);
    expect(after.y).toBeCloseTo(before.y);
  });

  it("stops zooming at its limits", () => {
    const view = fitViewport(880, 600);
    const limits = zoomLimits(880, 600, 0.05, 220);
    expect(zoomAt(view, 0, 0, 1e6, limits).scale).toBeCloseTo(limits.max);
    expect(zoomAt(view, 0, 0, 1e-6, limits).scale).toBeCloseTo(limits.min);
  });

  it("does not let the map be dragged out of reach", () => {
    const view = panBy(fitViewport(880, 600), -1e7, 1e7);
    expect(view.cx).toBeLessThanOrEqual(1.25);
    expect(view.cy).toBeGreaterThanOrEqual(-0.25);
  });

  it("keeps its centre and relative zoom when the canvas is resized", () => {
    const view = resizeViewport(fitViewport(880, 600), 440, 300);
    expect(view.cx).toBeCloseTo(0.5);
    expect(view.scale).toBeCloseTo(fitViewport(440, 300).scale);
  });
});
