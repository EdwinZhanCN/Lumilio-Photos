import { describe, expect, test as it } from "nsh/test";
import type { BrowseGroup, BrowseItem } from "../types";
import { bestMatchRowCount, splitBestMatches } from "./bestMatches";
import { assetFixture } from "../../../test/assets";

const item = (id: string): BrowseItem => ({
  type: "media_item",
  id: `media:${id}`,
  mediaItemId: id,
  asset: assetFixture({ asset_id: id }),
});

describe("bestMatchRowCount", () => {
  it("takes the count whose scaled row height stays closest to the target", () => {
    // 330 px tall at 3:2 is 495 px wide: two fill a 1000 px row at about 330,
    // three would have to shrink to about 220.
    expect(bestMatchRowCount([1.5, 1.5, 1.5, 1.5], 1000, 330, 2)).toBe(2);
    // Two would stretch a row of 3:2 photographs to about 450 px; three shrink it to about 300.
    expect(bestMatchRowCount([1.5, 1.5, 1.5, 1.5], 1340, 330, 2)).toBe(3);
  });

  it("always takes at least one item, even when it is wider than the row", () => {
    expect(bestMatchRowCount([4], 300, 330, 2)).toBe(1);
  });

  it("takes every item when they all fit", () => {
    expect(bestMatchRowCount([1, 1], 1000, 330, 2)).toBe(2);
    expect(bestMatchRowCount([], 1000, 330, 2)).toBe(0);
  });
});

describe("splitBestMatches", () => {
  const group: BrowseGroup = { key: "search:top_results", items: ["a", "b", "c"].map(item) };

  it("keeps the first row under the key and the rest as an ordinary group", () => {
    const result = splitBestMatches(
      [group, { key: "search:results", items: [item("d")] }],
      group.key,
      2,
    );
    expect(result.map((entry) => [entry.key, entry.items.length])).toEqual([
      ["search:top_results", 2],
      ["search:top_results:rest", 1],
      ["search:results", 1],
    ]);
  });

  it("leaves a group that already fits untouched", () => {
    expect(splitBestMatches([group], group.key, 3)).toEqual([group]);
  });
});
