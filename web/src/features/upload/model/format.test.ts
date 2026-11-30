import { describe, expect, it } from "vite-plus/test";
import { describeDuration, formatTransferSize } from "./format.ts";

describe("formatTransferSize", () => {
  it("keeps one decimal below 100 of a unit and none above", () => {
    expect(formatTransferSize(1.5 * 1024 ** 3)).toBe("1.5 GB");
    expect(formatTransferSize(131 * 1024 ** 2)).toBe("131 MB");
    expect(formatTransferSize(0)).toBe("0 Bytes");
  });
});

describe("describeDuration", () => {
  it("never reports less than a second", () => {
    expect(describeDuration(120)).toEqual({ unit: "seconds", value: 1 });
  });

  it("moves to minutes and hours", () => {
    expect(describeDuration(58_000)).toEqual({ unit: "seconds", value: 58 });
    expect(describeDuration(125_000)).toEqual({ unit: "minutes", value: 2 });
    expect(describeDuration(2 * 3_600_000)).toEqual({ unit: "hours", value: 2 });
  });
});
