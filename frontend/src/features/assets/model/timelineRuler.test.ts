import { describe, expect, test as it } from "nsh/test";
import {
  groupMonthKey,
  groupTimelineByYear,
  sectionAtOffset,
  timelineDensityLevel,
} from "./timelineRuler";
import { assetFixture } from "../../../test/assets";

describe("groupTimelineByYear", () => {
  it("places months in a newest-first year grid and keeps the first-row offset", () => {
    const matrix = groupTimelineByYear([
      { month: "2026-11", count: 40, offset: 0 },
      { month: "2026-08", count: 10, offset: 40 },
      { month: "2025-12", count: 4, offset: 50 },
      { month: "bad", count: 9, offset: 1 },
      { month: "2025-01", count: 0, offset: 80 },
    ]);

    expect(matrix.rows.map((row) => row.year)).toEqual([2026, 2025]);
    expect(matrix.rows[0].months[10]?.offset).toBe(0);
    expect(matrix.rows[0].months[7]?.count).toBe(10);
    expect(matrix.rows[0].months[0]).toBeNull();
    expect(matrix.rows[1].months[11]?.offset).toBe(50);
    expect(matrix.totalAssets).toBe(54);
    expect(matrix.maxCount).toBe(40);
    expect(matrix.latest?.month).toBe("2026-11");
  });

  it("is empty without dated counts", () => {
    const matrix = groupTimelineByYear([]);
    expect(matrix.rows).toEqual([]);
    expect(matrix.latest).toBeNull();
  });
});

describe("timelineDensityLevel", () => {
  it("keeps sparse months visible beside a peak month", () => {
    expect(timelineDensityLevel(0, 100)).toBe(0);
    expect(timelineDensityLevel(4, 100)).toBe(1);
    expect(timelineDensityLevel(16, 100)).toBe(2);
    expect(timelineDensityLevel(36, 100)).toBe(3);
    expect(timelineDensityLevel(100, 100)).toBe(4);
  });
});

describe("sectionAtOffset", () => {
  const sections = [{ top: 0 }, { top: 500 }, { top: 900 }];
  it("finds the section that holds an offset", () => {
    expect(sectionAtOffset(sections, 0)).toBe(sections[0]);
    expect(sectionAtOffset(sections, 650)).toBe(sections[1]);
    expect(sectionAtOffset(sections, 5000)).toBe(sections[2]);
  });
});

describe("groupMonthKey", () => {
  it("reads the month from the first dated asset in the sort order", () => {
    const group = {
      key: "date:month:2024-05",
      items: [
        {
          type: "media_item" as const,
          id: "media:a" as const,
          mediaItemId: "a",
          asset: assetFixture({
            asset_id: "a",
            taken_time: "2024-05-10T12:00:00Z",
            capture_offset_minutes: 0,
          }),
        },
      ],
    };
    expect(groupMonthKey(group, "date_captured")).toBe("2024-05");
    expect(groupMonthKey({ key: "x", items: [] }, "date_captured")).toBeNull();
  });
});
