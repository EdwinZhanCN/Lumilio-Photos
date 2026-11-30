import { describe, expect, it } from "vite-plus/test";
import {
  groupMonthKey,
  layoutHairlines,
  sectionAtOffset,
  yearMarksFromHairlines,
  yearMarksFromSections,
} from "./timelineRuler";

describe("layoutHairlines", () => {
  it("draws one hairline per month, newest first, as long as the month is busy", () => {
    const lines = layoutHairlines([
      { month: "2024-01", count: 10 },
      { month: "2025-03", count: 40 },
      { month: "2024-02", count: 20 },
      { month: "2024-03", count: 0 },
    ]);
    expect(lines.map((line) => line.month)).toEqual(["2025-03", "2024-02", "2024-01"]);
    expect(lines.map((line) => line.length)).toEqual([1, 0.5, 0.25]);
    expect(lines[0].at).toBe(0);
    expect(lines.at(-1)?.at).toBe(1);
  });

  it("labels the first hairline of each year", () => {
    const marks = yearMarksFromHairlines(
      layoutHairlines([
        { month: "2025-03", count: 1 },
        { month: "2025-01", count: 1 },
        { month: "2024-12", count: 1 },
      ]),
    );
    expect(marks.map((mark) => mark.year)).toEqual([2025, 2024]);
  });

  it("is empty without counts", () => {
    expect(layoutHairlines([])).toEqual([]);
  });
});

describe("year marks from loaded sections", () => {
  it("positions each year where its first section starts", () => {
    const marks = yearMarksFromSections(
      [
        { top: 0, month: "2025-03" },
        { top: 400, month: "2025-01" },
        { top: 1000, month: "2024-11" },
        { top: 1500, month: null },
      ],
      2000,
    );
    expect(marks).toEqual([
      { year: 2025, at: 0 },
      { year: 2024, at: 0.5 },
    ]);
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
          asset: { asset_id: "a", taken_time: "2024-05-10T12:00:00Z", capture_offset_minutes: 0 },
        },
      ],
    };
    expect(groupMonthKey(group, "date_captured")).toBe("2024-05");
    expect(groupMonthKey({ key: "x", items: [] }, "date_captured")).toBeNull();
  });
});
