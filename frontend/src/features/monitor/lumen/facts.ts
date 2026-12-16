// web/'s useLumenFacts and useAssetIndexingStats on nsh: the facts that exist
// today. Coverage per capability comes from `/assets/indexing/stats` (every
// 15 s), the nodes from `/admin/lumen/runtime` (every 5 s); each part says
// whether it is loading, failed or ready, and a failure keeps the last facts.
import type { components } from "lumilio-api";
import { api } from "../../../lib/session";
import type { LumenCapability, LumenCoverage, LumenFactStatus, LumenNodeFact } from "./types";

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

/** web/'s nodeVerdict: transport outranks compatibility. */
export function nodeVerdict(node: Pick<NodeRuntime, "transport" | "compatibility">): LumenNodeFact["verdict"] {
  if (node.transport === "unavailable") return "unavailable";
  if (node.transport !== "ready") return "connecting";
  if (node.compatibility === "incompatible") return "incompatible";
  if (node.compatibility !== "compatible") return "pending";
  return "active";
}

export function nodeFactOf(node: NodeRuntime): LumenNodeFact {
  const capabilities = new Set<LumenCapability>();
  for (const entry of node.tasks ?? []) {
    const capability = entry.task ? CAPABILITY_OF_TASK[entry.task] : null;
    if (!capability) continue;
    capabilities.add(capability);
    // The video reading is the same Image Semantic Analysis capability.
    if (capability === "semantic") capabilities.add("video_semantic");
  }
  return { id: node.id ?? node.endpoint ?? "", verdict: nodeVerdict(node), capabilities: [...capabilities], ratePerMinute: null, errorCode: node.error_code ?? null };
}

type Stats = Schemas["AssetIndexingStatsResponseDTO"];

/** web/'s coverageOf over normalizeAssetIndexingStats: a task's total falls back to its kind's total. */
export function coverageOf(data: Stats): LumenCoverage[] {
  const photos = data.photo_total ?? 0;
  const videos = data.video_total ?? 0;
  const tasks = (data.tasks ?? {}) as Partial<Record<LumenCapability, { indexed_count?: number; total_count?: number }>>;
  return COVERAGE_ORDER.map((capability) => ({
    capability,
    understood: tasks[capability]?.indexed_count ?? 0,
    total: tasks[capability]?.total_count ?? (capability === "video_semantic" ? videos : photos),
  }));
}

export async function loadCoverage(): Promise<{ items: LumenCoverage[]; reindexJobs: number }> {
  const { data, error } = await api.GET("/api/v1/assets/indexing/stats" as never, { params: { query: {} } } as never);
  if (!data) throw error ?? new Error("indexing stats failed");
  const stats = data as Stats;
  return { items: coverageOf(stats), reindexJobs: (stats as { reindex_jobs?: number }).reindex_jobs ?? 0 };
}

export async function loadNodes(): Promise<{ items: LumenNodeFact[]; discoveryDegraded: boolean }> {
  const { data, error } = await api.GET("/api/v1/admin/lumen/runtime" as never, {} as never);
  if (!data) throw error ?? new Error("lumen runtime failed");
  const runtime = data as Schemas["LumenRuntimeDTO"] & { nodes?: NodeRuntime[]; discovery_state?: string };
  return { items: (runtime.nodes ?? []).map(nodeFactOf).sort((a, b) => a.id.localeCompare(b.id)), discoveryDegraded: runtime.discovery_state === "degraded" };
}


/** web/'s useRebuildAssetIndexes: the capabilities to read again; it names the ones turned off. */
export async function rebuildIndexes(task: string, missingOnly: boolean): Promise<string[]> {
  const { data, error } = await api.POST("/api/v1/assets/indexing/rebuild" as never, { body: { tasks: [task], missing_only: missingOnly } } as never);
  if (!data) throw error ?? new Error("reindex failed");
  const result = data as { disabled_tasks?: string[]; data?: { disabled_tasks?: string[] } };
  return result.disabled_tasks ?? result.data?.disabled_tasks ?? [];
}
