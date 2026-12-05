import { describe, expect, it } from "vite-plus/test";
import type { LumenCoverage, LumenFacts, LumenNodeFact } from "./lumenMap";
import { lumenStatus } from "./lumenStatus";

const node = (over: Partial<LumenNodeFact> = {}): LumenNodeFact => ({
  id: "studio",
  verdict: "active",
  capabilities: ["semantic", "video_semantic"],
  ratePerMinute: null,
  errorCode: null,
  ...over,
});

function facts(
  understood: number,
  total: number,
  nodes: LumenNodeFact[] | "loading" | "error" = [node()],
  coverage: "ready" | "loading" | "error" = "ready",
): LumenFacts {
  const items: LumenCoverage[] =
    coverage === "ready" ? [{ capability: "semantic", understood, total }] : [];
  return {
    coverage: { status: coverage, items, reindexJobs: 0 },
    nodes: {
      status: typeof nodes === "string" ? nodes : "ready",
      items: typeof nodes === "string" ? [] : nodes,
      discoveryDegraded: false,
    },
  };
}

describe("lumenStatus", () => {
  it("says Lumen is reading while a node is connected and assets are unread", () => {
    expect(lumenStatus(facts(104, 133))).toMatchObject({
      kind: "reading",
      understood: 104,
      total: 133,
      tone: "busy",
    });
  });

  it("says everything is understood once coverage is complete, with or without a node", () => {
    expect(lumenStatus(facts(133, 133)).kind).toBe("allUnderstood");
    expect(lumenStatus(facts(133, 133, [])).kind).toBe("allUnderstood");
  });

  it("says no node is connected when none is active and something is unread", () => {
    expect(lumenStatus(facts(0, 133, [])).kind).toBe("noNode");
    expect(lumenStatus(facts(20, 133, [node({ verdict: "unavailable" })])).kind).toBe("noNode");
    expect(lumenStatus(facts(20, 133, [node({ verdict: "incompatible" })])).kind).toBe("noNode");
  });

  it("says there is nothing to read for an empty collection with a node", () => {
    expect(lumenStatus(facts(0, 0)).kind).toBe("empty");
  });

  it("does not claim reading when no connected node reads images", () => {
    const status = lumenStatus(facts(0, 50, [node({ capabilities: ["ocr"] })]));
    expect(status.kind).toBe("noSemantic");
    expect(status.tone).toBe("attention");
  });

  it("adds photos and videos together", () => {
    const both: LumenFacts = {
      coverage: {
        status: "ready",
        reindexJobs: 0,
        items: [
          { capability: "semantic", understood: 10, total: 20 },
          { capability: "video_semantic", understood: 5, total: 10 },
          { capability: "face", understood: 0, total: 20 },
        ],
      },
      nodes: { status: "ready", items: [node()], discoveryDegraded: false },
    };
    expect(lumenStatus(both)).toMatchObject({ understood: 15, total: 30 });
  });

  it("states what it cannot know", () => {
    expect(lumenStatus(facts(0, 0, [], "loading")).kind).toBe("loading");
    expect(lumenStatus(facts(0, 0, [], "error")).kind).toBe("error");
    expect(lumenStatus(facts(10, 20, "loading")).kind).toBe("loading");
    expect(lumenStatus(facts(10, 20, "error")).kind).toBe("progress");
  });
});
