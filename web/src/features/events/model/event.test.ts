import { describe, expect, it } from "vite-plus/test";
import { eventDateRange, eventName, eventTitle, type EventSummary } from "./event";

const event = {
  event_id: "550e8400-e29b-41d4-a716-446655440000",
  start_at: Date.UTC(2026, 0, 2, 12) * 1000,
  end_at: Date.UTC(2026, 0, 2, 14) * 1000,
  timezone: "UTC",
  is_hidden: false,
  media_count: 2,
  displayable_count: 2,
  canonical_media_count: 2,
  projected_media_count: 2,
} satisfies EventSummary;

describe("Event presentation", () => {
  it("formats a single day as one date", () => {
    expect(eventDateRange(event, "en-GB")).toBe("2 January 2026");
  });

  it("formats a span of days as one range, locale first", () => {
    const span = { ...event, end_at: Date.UTC(2026, 0, 4, 9) * 1000 };
    // ICU versions differ in the spaces around the range dash; the order is what matters.
    expect(eventDateRange(span, "en-GB").replace(/\s/g, "")).toBe("2–4January2026");
    expect(eventDateRange(span, "en-US")).toContain("2");
    expect(eventDateRange(span, "en-US")).toContain("4");
  });

  it("reads the days in the Event's own time zone", () => {
    const late = {
      ...event,
      start_at: Date.UTC(2026, 0, 2, 23, 30) * 1000,
      end_at: Date.UTC(2026, 0, 2, 23, 45) * 1000,
      timezone: "Asia/Tokyo",
    };
    expect(eventDateRange(late, "en-GB")).toBe("3 January 2026");
  });

  it("survives an unknown time zone name", () => {
    expect(eventDateRange({ ...event, timezone: "Not/AZone" }, "en-GB")).toBe("2 January 2026");
  });

  it("titles an Event by its dates, and by its name when a person gave one", () => {
    expect(eventTitle(event, "en-GB", "Undated")).toBe("2 January 2026");
    expect(eventTitle({ ...event, title_override: "  Walk  " }, "en-GB", "Undated")).toBe("Walk");
    expect(eventName({ title_override: "   " })).toBeUndefined();
  });

  it("has an honest fallback only when no start exists", () => {
    expect(eventTitle({}, "en-GB", "Undated")).toBe("Undated");
  });
});
