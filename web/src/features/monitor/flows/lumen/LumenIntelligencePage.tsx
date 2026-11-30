import { useState } from "react";
import { useI18n } from "@/lib/i18n.tsx";
import { useMessage } from "@/features/notifications";
import { useLumenFacts } from "../../api/useLumenFacts";
import { useLumenMap } from "../../api/useLumenMap";
import { extractRebuildResponseData, useRebuildAssetIndexes } from "../../api/useAssetIndexing";
import type { LumenCapability } from "../../model/lumenMap";
import { capabilityLabel } from "./capabilityLabels";
import { LumenIntelligenceView } from "./LumenIntelligenceView";
import { ReindexDialog } from "./ReindexDialog";

/** What the rebuild endpoint calls each capability. */
const TASK_OF: Record<LumenCapability, string | null> = {
  semantic: "semantic",
  video_semantic: "video_semantic",
  face: "face",
  ocr: "ocr",
  bioclip: null,
};

/**
 * Lumen Intelligence: the map of meaning, with the facts that exist today in
 * its docked panel. The map layers come from `useLumenMap` (unavailable until
 * the Server serves them); coverage and nodes come from the live endpoints.
 */
export function LumenIntelligencePage() {
  const { t } = useI18n();
  const showMessage = useMessage();
  const map = useLumenMap();
  const facts = useLumenFacts();
  const rebuild = useRebuildAssetIndexes();
  const [reindexing, setReindexing] = useState<LumenCapability | null>(null);

  const close = () => {
    setReindexing(null);
    rebuild.reset();
  };

  return (
    <>
      <LumenIntelligenceView
        map={map}
        facts={facts}
        reindexPending={rebuild.isPending}
        onReindex={setReindexing}
      />
      <ReindexDialog
        capability={reindexing}
        coverage={facts.coverage.items.find((item) => item.capability === reindexing)}
        queuedJobs={facts.coverage.reindexJobs}
        pending={rebuild.isPending}
        error={rebuild.error}
        onClose={close}
        onConfirm={(capability, missingOnly) => {
          const task = TASK_OF[capability];
          if (!task) return;
          rebuild.mutate(
            { body: { tasks: [task], missing_only: missingOnly } },
            {
              onSuccess: (result) => {
                close();
                const disabled = extractRebuildResponseData(result)?.disabled_tasks;
                if (disabled && disabled.length > 0) {
                  const names = disabled
                    .map((key) => {
                      const found = (Object.keys(TASK_OF) as LumenCapability[]).find(
                        (capabilityKey) => TASK_OF[capabilityKey] === key,
                      );
                      return found ? capabilityLabel[found](t) : key;
                    })
                    .join(", ");
                  showMessage(
                    "info",
                    t(
                      "monitor.lumen.reindex.disabled",
                      "These capabilities are turned off in the settings: {{names}}.",
                      { names },
                    ),
                  );
                }
              },
            },
          );
        }}
      />
    </>
  );
}
