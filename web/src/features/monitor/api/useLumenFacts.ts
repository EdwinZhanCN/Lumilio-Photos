import { useMemo } from "react";
import type { components } from "@/lib/http-commons/schema";
import { nodeVerdict } from "../model/capabilityVocabulary";
import type {
  LumenCapability,
  LumenCoverage,
  LumenFacts,
  LumenFactStatus,
  LumenNodeFact,
} from "../model/lumenMap";
import { useAssetIndexingStats, type AssetIndexingStats } from "./useAssetIndexing";
import { useLumenRuntime, type LumenNodeRuntime } from "./useLumenRuntime";

type NodeTask = NonNullable<components["schemas"]["dto.LumenNodeTaskDTO"]["task"]>;

const CAPABILITY_OF_TASK: Record<NodeTask, LumenCapability | null> = {
  semantic_image_embed: "semantic",
  semantic_text_embed: null,
  bioclip_classify: "bioclip",
  ocr: "ocr",
  face_recognition: "face",
};

const COVERAGE_ORDER: readonly LumenCapability[] = [
  "semantic",
  "video_semantic",
  "face",
  "ocr",
  "bioclip",
];

function coverageOf(stats: AssetIndexingStats): LumenCoverage[] {
  return COVERAGE_ORDER.map((capability) => ({
    capability,
    understood: stats.tasks[capability].indexedCount,
    total: stats.tasks[capability].totalCount,
  }));
}

function nodeFactOf(node: LumenNodeRuntime): LumenNodeFact {
  const capabilities = new Set<LumenCapability>();
  for (const entry of node.tasks ?? []) {
    const capability = entry.task ? CAPABILITY_OF_TASK[entry.task] : null;
    if (!capability) continue;
    capabilities.add(capability);
    // The video reading is the same Image Semantic Analysis capability.
    if (capability === "semantic") capabilities.add("video_semantic");
  }
  return {
    id: node.id ?? node.endpoint ?? "",
    verdict: nodeVerdict(node),
    capabilities: [...capabilities],
    // The Server reports no rate per node yet.
    ratePerMinute: null,
    errorCode: node.error_code ?? null,
  };
}

function statusOf(query: {
  isError: boolean;
  isLoading: boolean;
  data?: unknown;
}): LumenFactStatus {
  if (query.data) return "ready";
  if (query.isError) return "error";
  return query.isLoading ? "loading" : "error";
}

/**
 * The facts of the docked panel and the status sentence, from the endpoints
 * that exist today: indexing coverage per capability and the Lumen runtime.
 */
export function useLumenFacts(): LumenFacts {
  const statsQuery = useAssetIndexingStats();
  const runtimeQuery = useLumenRuntime(5000);
  const stats = statsQuery.stats;
  const runtime = runtimeQuery.data;

  return useMemo<LumenFacts>(
    () => ({
      coverage: {
        status: statusOf({
          data: stats,
          isError: statsQuery.isError,
          isLoading: statsQuery.isLoading,
        }),
        items: stats ? coverageOf(stats) : [],
        reindexJobs: stats?.reindexJobs ?? 0,
      },
      nodes: {
        status: statusOf({
          data: runtime,
          isError: runtimeQuery.isError,
          isLoading: runtimeQuery.isLoading,
        }),
        items: (runtime?.nodes ?? []).map(nodeFactOf).sort((a, b) => a.id.localeCompare(b.id)),
        discoveryDegraded: runtime?.discovery_state === "degraded",
      },
    }),
    [
      stats,
      statsQuery.isError,
      statsQuery.isLoading,
      runtime,
      runtimeQuery.isError,
      runtimeQuery.isLoading,
    ],
  );
}
