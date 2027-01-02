import { describe, expect, test as it } from "nsh/test";
import type { LumenCoverage, LumenFacts, LumenNodeFact } from "./types";
import { lumiStatus } from "./status";

const node = (over: Partial<LumenNodeFact> = {}): LumenNodeFact => ({
  id: "studio",
  verdict: "active",
  capabilities: ["semantic", "video_semantic"],
  ratePerMinute: null,
  errorCode: null,
  ...over,
});

function facts(understood: number, total: number, nodes: LumenNodeFact[] | "loading" | "error" = [node()], coverage: "ready" | "loading" | "error" = "ready"): LumenFacts {
  const items: LumenCoverage[] = coverage === "ready" ? [{ capability: "semantic", understood, total }] : [];
  return {
    coverage: { status: coverage, items, reindexJobs: 0 },
    nodes: {
      status: typeof nodes === "string" ? nodes : "ready",
      items: typeof nodes === "string" ? [] : nodes,
      discoveryDegraded: false,
    },
  };
}

describe("lumiStatus", () => {
  it("says Lumi is reading while a node is connected and assets are unread", () => {
    expect(lumiStatus(facts(104, 133), true)).toMatchObject({
      kind: "reading",
      understood: 104,
      total: 133,
      tone: "busy",
    });
  });

  it("says everything is understood once coverage is complete, with or without a node", () => {
    expect(lumiStatus(facts(133, 133), true).kind).toBe("allUnderstood");
    expect(lumiStatus(facts(133, 133, []), true).kind).toBe("allUnderstood");
  });

  it("says assets wait when something is unread and no active node reads images", () => {
    for (const nodes of [[], [node({ verdict: "unavailable" })], [node({ verdict: "incompatible" })], [node({ capabilities: ["ocr"] })]])
      expect(lumiStatus(facts(20, 133, nodes), true)).toMatchObject({ kind: "waiting", tone: "attention" });
  });

  it("asks for nothing while Image Semantic Analysis is off", () => {
    expect(lumiStatus(facts(20, 133, []), false)).toMatchObject({ kind: "off", tone: "ok" });
    expect(lumiStatus(facts(133, 133, []), false).kind).toBe("allUnderstood");
  });

  it("says there is nothing to read for an empty collection with a node", () => {
    expect(lumiStatus(facts(0, 0), true).kind).toBe("empty");
    expect(lumiStatus(facts(0, 0, []), true).kind).toBe("noNode");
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
    expect(lumiStatus(both, true)).toMatchObject({ understood: 15, total: 30 });
  });

  it("states what it cannot know", () => {
    expect(lumiStatus(facts(0, 0, [], "loading"), true).kind).toBe("loading");
    expect(lumiStatus(facts(0, 0, [], "error"), true).kind).toBe("error");
    expect(lumiStatus(facts(10, 20, "loading"), true).kind).toBe("loading");
    expect(lumiStatus(facts(10, 20, "error"), true).kind).toBe("progress");
  });
});
