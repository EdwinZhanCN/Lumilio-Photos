// The fact types of web/'s Lumen Intelligence (monitor/model/lumenMap.ts,
// contract 1). Only the facts that exist today: the map's layers are not
// served (web/'s useLumenMap is always "unavailable"), so their types stay out.
export type LumenCapability = "semantic" | "video_semantic" | "face" | "ocr" | "bioclip";

export interface LumenCoverage {
  capability: LumenCapability;
  understood: number;
  total: number;
}

/** A Lumen node as the runtime reports it, with the rate the Server does not report yet. */
export interface LumenNodeFact {
  id: string;
  verdict: "unavailable" | "connecting" | "pending" | "incompatible" | "active";
  capabilities: readonly LumenCapability[];
  /** Assets finished per minute; `null` while the Server reports no rate. */
  ratePerMinute: number | null;
  errorCode: string | null;
}

export type LumenFactStatus = "loading" | "error" | "ready";

/** The facts the docked panel and the status sentence read. */
export interface LumenFacts {
  coverage: { status: LumenFactStatus; items: readonly LumenCoverage[]; reindexJobs: number };
  nodes: { status: LumenFactStatus; items: readonly LumenNodeFact[]; discoveryDegraded: boolean };
}
