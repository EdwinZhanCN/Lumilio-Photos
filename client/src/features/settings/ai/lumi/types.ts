// What Settings → AI knows of Lumi: how much each capability has read, and the
// nodes as the runtime reports them.
export type LumenCapability = "semantic" | "video_semantic" | "face" | "ocr" | "bioclip";

export interface LumenCoverage {
  capability: LumenCapability;
  understood: number;
  total: number;
}

/** A Lumi node as the runtime reports it. */
export interface LumenNodeFact {
  id: string;
  verdict: "unavailable" | "connecting" | "pending" | "incompatible" | "active";
  capabilities: readonly LumenCapability[];
  /** Assets finished per minute; `null` when several nodes could have done the work. */
  ratePerMinute: number | null;
}

export type LumenFactStatus = "loading" | "error" | "ready";

export interface LumenFacts {
  coverage: { status: LumenFactStatus; items: readonly LumenCoverage[]; /** Assets to read, and those of them that wait for a node. */ queued: number; waiting: number; reindexJobs: number };
  nodes: { status: LumenFactStatus; items: readonly LumenNodeFact[]; discoveryDegraded: boolean };
}
