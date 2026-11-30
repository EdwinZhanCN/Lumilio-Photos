import type { TFunction } from "i18next";
import type { ProcessingStage } from "../api/useProcessing";

/** A count with its unit: "3 files", "1 update", "2 runs", "1 Repository". */
export function stageCount(t: TFunction, unit: ProcessingStage["unit"], count: number): string {
  switch (unit) {
    case "repositories":
      return t("monitor.processing.units.repository", "{{count}} Repository", { count });
    case "updates":
      return t("monitor.processing.units.update", "{{count}} update", { count });
    case "runs":
      return t("monitor.processing.units.run", "{{count}} run", { count });
    default:
      return t("monitor.processing.units.file", "{{count}} file", { count });
  }
}
