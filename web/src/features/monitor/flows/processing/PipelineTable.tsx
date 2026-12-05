import { RotateCw, TriangleAlert } from "lucide-react";
import {
  Badge,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
} from "@lumilio/ui";
import { Timestamp } from "@/components/ledger";
import { useI18n } from "@/lib/i18n.tsx";
import type { ProcessingStage } from "../../api/useProcessing";
import { stageCount } from "../../model/stageCounts";
import { stageLabel, unitLabel } from "../../model/stageVocabulary";

/**
 * One row per stage. Waiting, running, and failed are tabular numbers with
 * zeros muted; only a stage that is failing or retrying says so in a badge.
 */
export function PipelineTable({ stages }: { stages: ProcessingStage[] }) {
  const { t, i18n } = useI18n();
  const format = (value: number) => new Intl.NumberFormat(i18n.language).format(value);
  return (
    // Narrow containers drop Running and Last activity rather than scroll sideways.
    <Table aria-label={t("monitor.processing.pipeline.label", "Pipeline")}>
      <TableHead>
        <TableRow>
          <TableHeaderCell>{t("monitor.processing.pipeline.stage", "Stage")}</TableHeaderCell>
          <TableHeaderCell align="right">
            {t("monitor.processing.pipeline.waiting", "Waiting")}
          </TableHeaderCell>
          <TableHeaderCell align="right" hideBelow="sm">
            {t("monitor.processing.pipeline.running", "Running")}
          </TableHeaderCell>
          <TableHeaderCell align="right">
            {t("monitor.processing.pipeline.failed", "Failed")}
          </TableHeaderCell>
          <TableHeaderCell hideBelow="lg">
            {t("monitor.processing.pipeline.lastActivity", "Last activity")}
          </TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {stages.map((stage) => {
          const waiting = stage.queued ?? 0;
          const running = stage.running ?? 0;
          const failed = stage.failed ?? 0;
          const retrying = stage.retrying ?? 0;
          return (
            <TableRow key={stage.id}>
              <TableCell wrap>
                <span className="flex flex-col py-1.5">
                  <span className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                    <span className="font-medium">{stageLabel(t, stage.id)}</span>
                    {failed > 0 ? (
                      <Badge tone="warning" icon={<TriangleAlert aria-hidden />}>
                        {t("monitor.processing.state.failing", "Failing")}
                      </Badge>
                    ) : retrying > 0 ? (
                      <Badge tone="warning" icon={<RotateCw aria-hidden />}>
                        {t("monitor.processing.state.retrying", "Retrying {{what}}", {
                          what: stageCount(t, stage.unit, retrying),
                        })}
                      </Badge>
                    ) : null}
                  </span>
                  <span className="text-caption text-fg-muted">{unitLabel(t, stage.unit, 2)}</span>
                </span>
              </TableCell>
              <TableCell numeric zero={waiting === 0}>
                {format(waiting)}
              </TableCell>
              <TableCell numeric zero={running === 0} hideBelow="sm">
                {format(running)}
              </TableCell>
              <TableCell numeric zero={failed === 0}>
                {format(failed)}
              </TableCell>
              <TableCell muted hideBelow="lg">
                <Timestamp value={stage.last_activity_at} />
              </TableCell>
            </TableRow>
          );
        })}
      </TableBody>
    </Table>
  );
}
