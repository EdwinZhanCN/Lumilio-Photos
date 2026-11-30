import { describe, expect, it } from "vitest";
import { formatMediaDuration, justifiedRows } from "./justifiedRows";

describe("justifiedRows", () => {
  it("fills every full row to the container width including gaps", () => {
    const boxes = Array.from({ length: 12 }, () => ({ width: 300, height: 200 }));
    const rows = justifiedRows(boxes, 800, 160, 2);
    expect(rows.length).toBeGreaterThan(1);
    for (const row of rows.slice(0, -1)) {
      const total = row.reduce((sum, tile) => sum + tile.width, 0) + 2 * (row.length - 1);
      expect(total).toBe(800);
    }
  });

  it("keeps the target height on a short last row", () => {
    const rows = justifiedRows([{ width: 300, height: 200 }], 1000, 160, 2);
    expect(rows).toHaveLength(1);
    expect(rows[0][0].height).toBe(160);
  });

  it("returns nothing without width and formats durations", () => {
    expect(justifiedRows([{}], 0, 160, 2)).toEqual([]);
    expect(formatMediaDuration(75)).toBe("1:15");
    expect(formatMediaDuration(undefined)).toBe("");
  });
});
