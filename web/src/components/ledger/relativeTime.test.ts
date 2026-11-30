import { describe, expect, it } from "vitest";
import { formatRelativeTime, toDate } from "./relativeTime";

const now = new Date("2026-11-30T12:00:00Z");

describe("formatRelativeTime", () => {
  it("rounds to the largest whole unit", () => {
    expect(formatRelativeTime(new Date("2026-11-30T10:00:00Z"), "en", now)).toBe("2 hours ago");
    expect(formatRelativeTime(new Date("2026-11-29T12:00:00Z"), "en", now)).toBe("yesterday");
    expect(formatRelativeTime(new Date("2026-11-30T11:57:00Z"), "en", now)).toBe("3 minutes ago");
    expect(formatRelativeTime(new Date("2025-10-30T12:00:00Z"), "en", now)).toBe("last year");
  });

  it("says now under a minute, in either direction", () => {
    expect(formatRelativeTime(new Date("2026-11-30T11:59:30Z"), "en", now)).toBe("now");
    expect(formatRelativeTime(new Date("2026-11-30T12:00:20Z"), "en", now)).toBe("now");
  });

  it("follows the locale", () => {
    expect(formatRelativeTime(new Date("2026-11-30T10:00:00Z"), "zh", now)).toBe("2小时前");
  });
});

describe("toDate", () => {
  it("returns null for an absent or invalid value", () => {
    expect(toDate(null)).toBeNull();
    expect(toDate("")).toBeNull();
    expect(toDate("not a date")).toBeNull();
    expect(toDate("2026-11-30T10:00:00Z")?.toISOString()).toBe("2026-11-30T10:00:00.000Z");
  });
});
