// What Lumi has read and which nodes read for it. Coverage per capability comes
// from `/assets/indexing/stats` and what is left to read from `/admin/processing`
// (every 15 s), the nodes from
// `/admin/lumen/runtime` (every 5 s), while the page shows; each part says
// whether it is loading, failed or ready, and a failure keeps the last facts.
import { cleanup, signal, type Accessor } from "nsh";
import type { components } from "lumilio-api";
import { api } from "../../../../lib/session";
import { PageActive } from "../../../../lib/pageActive";
import { repeat } from "../../../../lib/repeat";
import type { LumenCapability, LumenCoverage, LumenFacts, LumenNodeFact } from "./types";

type Schemas = components["schemas"];
type NodeRuntime = Schemas["LumenNodeRuntimeDTO"];
type NodeTask = NonNullable<Schemas["LumenNodeTaskDTO"]["task"]>;

const CAPABILITY_OF_TASK: Record<NodeTask, LumenCapability | null> = {
  semantic_image_embed: "semantic",
  semantic_text_embed: null,
  bioclip_classify: "bioclip",
  ocr: "ocr",
  face_recognition: "face",
};

const COVERAGE_ORDER: readonly LumenCapability[] = ["semantic", "video_semantic", "face", "ocr", "bioclip"];

/** Transport outranks compatibility. */
function nodeVerdict(node: Pick<NodeRuntime, "transport" | "compatibility">): LumenNodeFact["verdict"] {
  if (node.transport === "unavailable") return "unavailable";
  if (node.transport !== "ready") return "connecting";
  if (node.compatibility === "incompatible") return "incompatible";
  if (node.compatibility !== "compatible") return "pending";
  return "active";
}

function nodeFactOf(node: NodeRuntime): LumenNodeFact {
  const capabilities = new Set<LumenCapability>();
  for (const entry of node.tasks ?? []) {
    const capability = entry.task ? CAPABILITY_OF_TASK[entry.task] : null;
    if (!capability) continue;
    capabilities.add(capability);
    // The video reading is the same Image Semantic Analysis capability.
    if (capability === "semantic") capabilities.add("video_semantic");
  }
  return { id: node.id ?? node.endpoint ?? "", verdict: nodeVerdict(node), capabilities: [...capabilities], ratePerMinute: node.rate_per_minute ?? null };
}

type Stats = Schemas["AssetIndexingStatsResponseDTO"];

/** A task's total falls back to its kind's total. */
function coverageOf(data: Stats): LumenCoverage[] {
  const photos = data.photo_total ?? 0;
  const videos = data.video_total ?? 0;
  const tasks = (data.tasks ?? {}) as Partial<Record<LumenCapability, { indexed_count?: number; total_count?: number }>>;
  return COVERAGE_ORDER.map((capability) => ({
    capability,
    understood: tasks[capability]?.indexed_count ?? 0,
    total: tasks[capability]?.total_count ?? (capability === "video_semantic" ? videos : photos),
  }));
}

async function loadCoverage(): Promise<{ items: LumenCoverage[]; queued: number; waiting: number; reindexJobs: number }> {
  const [{ data, error }, processing] = await Promise.all([api.GET("/api/v1/assets/indexing/stats", { params: { query: {} } }), api.GET("/api/v1/admin/processing", {})]);
  if (!data) throw error ?? new Error("indexing stats failed");
  if (!processing.data) throw processing.error ?? new Error("processing summary failed");
  const stats = data as Stats;
  return {
    items: coverageOf(stats),
    // Every task carries the one number: an asset is read whole.
    queued: stats.tasks?.semantic?.queued_jobs ?? 0,
    waiting: processing.data.overview?.awaiting_node ?? 0,
    reindexJobs: (stats as { reindex_jobs?: number }).reindex_jobs ?? 0,
  };
}

async function loadNodes(): Promise<{ items: LumenNodeFact[]; discoveryDegraded: boolean }> {
  const { data, error } = await api.GET("/api/v1/admin/lumen/runtime", {});
  if (!data) throw error ?? new Error("lumen runtime failed");
  const runtime = data as Schemas["LumenRuntimeDTO"] & { nodes?: NodeRuntime[]; discovery_state?: string };
  return { items: (runtime.nodes ?? []).map(nodeFactOf).sort((a, b) => a.id.localeCompare(b.id)), discoveryDegraded: runtime.discovery_state === "degraded" };
}

/** The capabilities to read again; it names the ones turned off. */
export async function rebuildIndexes(capability: LumenCapability, missingOnly: boolean): Promise<string[]> {
  const { data, error } = await api.POST("/api/v1/assets/indexing/rebuild", { body: { tasks: [capability], missing_only: missingOnly } });
  if (!data) throw error ?? new Error("reindex failed");
  return data.disabled_tasks ?? [];
}

/** Follows the facts for as long as the calling component lives. */
export function followLumi(): { facts: Accessor<LumenFacts>; readCoverage: () => Promise<void> } {
  const facts = signal<LumenFacts>({ coverage: { status: "loading", items: [], queued: 0, waiting: 0, reindexJobs: 0 }, nodes: { status: "loading", items: [], discoveryDegraded: false } });
  // A failed read keeps the last facts it had; only a first failure is an error.
  const readCoverage = () =>
    loadCoverage().then(
      (coverage) => facts.set({ ...facts(), coverage: { status: "ready", ...coverage } }),
      () => (facts().coverage.status === "ready" ? undefined : facts.set({ ...facts(), coverage: { ...facts().coverage, status: "error" } })),
    );
  const readNodes = () =>
    loadNodes().then(
      (nodes) => facts.set({ ...facts(), nodes: { status: "ready", ...nodes } }),
      () => (facts().nodes.status === "ready" ? undefined : facts.set({ ...facts(), nodes: { ...facts().nodes, status: "error" } })),
    );
  cleanup(repeat(() => 15_000, readCoverage, PageActive()));
  cleanup(repeat(() => 5_000, readNodes, PageActive()));
  return { facts, readCoverage };
}
