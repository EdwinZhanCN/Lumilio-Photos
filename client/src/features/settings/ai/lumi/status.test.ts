import { describe, expect, test as it } from "nsh/test";
import type { LumenCapability, LumenCoverage, LumenFacts, LumenNodeFact } from "./types";
import { lumiStatus } from "./status";

const node = (over: Partial<LumenNodeFact> = {}): LumenNodeFact => ({
  id: "studio",
  verdict: "active",
  capabilities: ["semantic", "video_semantic"],
  ratePerMinute: null,
  ...over,
});

function facts(understood: number, total: number, nodes: LumenNodeFact[] | "loading" | "error" = [node()], coverage: "ready" | "loading" | "error" = "ready"): LumenFacts {
  const items: LumenCoverage[] = coverage === "ready" ? [{ capability: "semantic", understood, total }] : [];
  return {
    coverage: { status: coverage, items, queued: coverage === "ready" ? total - understood : 0, reindexJobs: 0 },
    nodes: {
      status: typeof nodes === "string" ? nodes : "ready",
      items: typeof nodes === "string" ? [] : nodes,
      discoveryDegraded: false,
    },
  };
}

const all: LumenCapability[] = ["semantic", "video_semantic"];

describe("lumiStatus", () => {
  it("says Lumi is reading while a node is connected and assets are unread", () => {
    expect(lumiStatus(facts(104, 133), all)).toMatchObject({
      kind: "reading",
      understood: 104,
      total: 133,
      tone: "busy",
    });
  });

  it("says everything is understood once coverage is complete, with or without a node", () => {
    expect(lumiStatus(facts(133, 133), all).kind).toBe("allUnderstood");
    expect(lumiStatus(facts(133, 133, []), all).kind).toBe("allUnderstood");
  });

  it("says assets wait while a capability that is on has no active node", () => {
    for (const nodes of [[], [node({ verdict: "unavailable" })], [node({ verdict: "incompatible" })], [node({ capabilities: ["ocr"] })]])
      expect(lumiStatus(facts(20, 133, nodes), all)).toMatchObject({ kind: "waiting", queued: 113, tone: "attention" });
    // The Server reads an asset whole: a node that only reads images does not do for OCR.
    expect(lumiStatus(facts(20, 133), ["semantic", "ocr"]).kind).toBe("waiting");
    expect(lumiStatus(facts(20, 133), ["semantic", "bioclip"]).kind).toBe("reading");
  });

  it("claims neither reading nor waiting while nothing is asked for", () => {
    const idle = facts(20, 133);
    expect(lumiStatus({ ...idle, coverage: { ...idle.coverage, queued: 0 } }, all)).toMatchObject({ kind: "progress", tone: "ok" });
  });

  it("asks for nothing while Image Semantic Analysis is off", () => {
    expect(lumiStatus(facts(20, 133, []), [])).toMatchObject({ kind: "off", tone: "ok" });
    expect(lumiStatus(facts(133, 133, []), []).kind).toBe("allUnderstood");
  });

  it("says there is nothing to read for an empty collection with a node", () => {
    expect(lumiStatus(facts(0, 0), all).kind).toBe("empty");
    expect(lumiStatus(facts(0, 0, []), all).kind).toBe("noNode");
  });

  it("adds photos and videos together", () => {
    const both: LumenFacts = {
      coverage: {
        status: "ready",
        queued: 15,
        reindexJobs: 0,
        items: [
          { capability: "semantic", understood: 10, total: 20 },
          { capability: "video_semantic", understood: 5, total: 10 },
          { capability: "face", understood: 0, total: 20 },
        ],
      },
      nodes: { status: "ready", items: [node()], discoveryDegraded: false },
    };
    expect(lumiStatus(both, all)).toMatchObject({ understood: 15, total: 30 });
    // Videos wait for nothing while reading them is off.
    expect(lumiStatus(both, ["semantic"])).toMatchObject({ understood: 10, total: 20 });
  });

  it("states what it cannot know", () => {
    expect(lumiStatus(facts(0, 20, []), null).kind).toBe("loading");
    expect(lumiStatus(facts(0, 0, [], "loading"), all).kind).toBe("loading");
    expect(lumiStatus(facts(0, 0, [], "error"), all).kind).toBe("error");
    expect(lumiStatus(facts(10, 20, "loading"), all).kind).toBe("loading");
    expect(lumiStatus(facts(10, 20, "error"), all).kind).toBe("progress");
  });
});
