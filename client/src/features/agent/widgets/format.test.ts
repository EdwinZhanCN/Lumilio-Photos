// web/'s format helpers (contract 1).
import { expect, test } from "nsh/test";
import { dateRangeLabel, typeCount, widgetDelta } from "./format";

test("a date range reads as one year or a span", () => {
  expect(dateRangeLabel({ from: "2023-01-02T00:00:00Z", to: "2023-12-31T00:00:00Z" } as never)).toBe("2023");
  expect(dateRangeLabel({ from: "2021-01-02T00:00:00Z", to: "2024-02-01T00:00:00Z" } as never)).toBe("2021–2024");
  expect(dateRangeLabel(undefined)).toBe("");
});
test("type counts accept the backend's, lowercase and handoff casing", () => {
  expect(typeCount({ PHOTO: 3, image: 2, VIDEO: 4 } as never, "image")).toBe(5);
  expect(typeCount({ PHOTO: 3, VIDEO: 4 } as never, "video")).toBe(4);
});
test("only a live set shows growth since it was pinned", () => {
  expect(widgetDelta({ mode: "live", count: 10, liveCount: 13 })).toBe(3);
  expect(widgetDelta({ mode: "frozen", count: 10, liveCount: 13 })).toBe(0);
  expect(widgetDelta({ mode: "live", count: 10, liveCount: 8 })).toBe(0);
});
