import { afterEach, describe, expect, it } from "vite-plus/test";
import {
  containedPictureBox,
  rememberViewerOrigin,
  tileFor,
} from "./viewerTransition";

const added: HTMLElement[] = [];

/** A wall group with one tile per asset id, as the galleries render them. */
function group(key: string, assetIds: string[]) {
  const section = document.createElement("section");
  section.dataset.groupKey = key;
  for (const assetId of assetIds) {
    const tile = document.createElement("div");
    tile.dataset.assetId = assetId;
    const button = document.createElement("div");
    button.setAttribute("role", "button");
    tile.appendChild(button);
    section.appendChild(tile);
  }
  document.body.appendChild(section);
  added.push(section);
  return section;
}

const tileIn = (section: HTMLElement, assetId: string) =>
  section.querySelector<HTMLElement>(`[data-asset-id="${assetId}"]`)!;

afterEach(() => {
  added.splice(0).forEach((element) => element.remove());
  rememberViewerOrigin("", null);
});

describe("the tile a picture returns to", () => {
  it("is the activated tile, not the first tile that shows the same asset", () => {
    const best = group("search:top_results", ["a", "b"]);
    const all = group("search:results", ["c", "a", "b"]);

    rememberViewerOrigin("a", tileIn(all, "a").firstElementChild);

    expect(tileFor("a")).toBe(tileIn(all, "a"));
    expect(tileFor("a")).not.toBe(tileIn(best, "a"));
  });

  it("is in the activated tile's group after moving to another asset", () => {
    group("search:top_results", ["a", "b"]);
    const all = group("search:results", ["c", "a", "b"]);

    rememberViewerOrigin("a", tileIn(all, "a"));

    expect(tileFor("b")).toBe(tileIn(all, "b"));
  });

  it("falls back to the first tile when nothing was activated", () => {
    const best = group("search:top_results", ["a"]);
    group("search:results", ["a"]);

    expect(tileFor("a")).toBe(tileIn(best, "a"));
  });
});

describe("where the viewer draws a picture", () => {
  const stage = { x: 0, y: 0, w: 1000, h: 600 };

  it("contains it in the stage", () => {
    expect(containedPictureBox(stage, 2)).toEqual({ x: 0, y: 50, w: 1000, h: 500 });
  });

  it("never draws it larger than the original", () => {
    expect(containedPictureBox(stage, 1.5, { width: 300, height: 200 })).toEqual({
      x: 350,
      y: 200,
      w: 300,
      h: 200,
    });
  });
});
