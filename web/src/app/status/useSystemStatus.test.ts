import { describe, expect, it } from "vite-plus/test";
import { resolveSystemStatus } from "./useSystemStatus";

const processing = (state: "idle" | "busy" | "attention" | "unknown", waiting = 0, failed = 0) => ({
  state,
  waiting,
  failed,
});

describe("resolveSystemStatus", () => {
  it("is up to date when nothing is waiting", () => {
    expect(resolveSystemStatus("reachable", processing("idle"))).toEqual({
      kind: "upToDate",
      tone: "idle",
    });
  });
  it("reports waiting assets as processing", () => {
    expect(resolveSystemStatus("reachable", processing("busy", 12))).toEqual({
      kind: "processing",
      tone: "busy",
      count: 12,
    });
  });
  it("reports failures as needing attention", () => {
    expect(resolveSystemStatus("reachable", processing("attention", 0, 1))).toEqual({
      kind: "needsAttention",
      tone: "attention",
      count: 1,
    });
  });
  it("treats an unreachable server as attention whatever processing says", () => {
    expect(resolveSystemStatus("unreachable", processing("idle"))).toEqual({
      kind: "unreachable",
      tone: "attention",
    });
  });
  it("says nothing while the state is unknown", () => {
    expect(resolveSystemStatus("unknown", processing("unknown"))).toBeNull();
    expect(resolveSystemStatus("reachable", processing("unknown"))).toBeNull();
  });
});
