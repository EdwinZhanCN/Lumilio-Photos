import { useMemo } from "react";
import { cx } from "@lumilio/ui";
import { GRAPH_HEIGHT, GRAPH_WIDTH, buildGraph } from "../../model/graph.ts";
import type { TransferMeter } from "../../model/transfer-meter.ts";

interface SpeedGraphProps {
  meter: TransferMeter;
  /** Whole percent complete; the graph is the progress bar. */
  percent: number;
  /** Name of the progress bar for assistive technology. */
  label: string;
  /** The speed now, already worded ("131 MB a second"); omitted when there is none. */
  speedLabel?: string;
  /** Finished: the record stays, in grey, without the hairline for the speed now. */
  finished: boolean;
}

/**
 * One graph, 72 px high, that is both the progress bar and the speed record.
 * It fills from left to right as the job completes; its height at each point
 * is the throughput at that moment. It redraws only when its meter changes,
 * which is when a new sample arrives.
 */
export default function SpeedGraph({
  meter,
  percent,
  label,
  speedLabel,
  finished,
}: SpeedGraphProps) {
  const graph = useMemo(() => buildGraph(meter), [meter]);
  const labelTop = Math.max(14, Math.min(86, graph.nowTopPercent));

  return (
    <div className="relative h-18 overflow-hidden rounded-sm border border-border bg-bg-sunken">
      <div
        role="progressbar"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={percent}
        className="size-full"
      >
        <svg
          viewBox={`0 0 ${GRAPH_WIDTH} ${GRAPH_HEIGHT}`}
          preserveAspectRatio="none"
          aria-hidden="true"
          className="block size-full"
        >
          <path d={graph.area} className={finished ? "fill-fg-subtle/22" : "fill-accent/22"} />
          <path
            d={graph.edge}
            fill="none"
            strokeWidth={1.5}
            vectorEffect="non-scaling-stroke"
            className={finished ? "stroke-fg-subtle" : "stroke-accent"}
          />
        </svg>
      </div>
      {!finished && speedLabel ? (
        <>
          <div
            aria-hidden
            className="absolute inset-x-0 h-px bg-fg/55"
            style={{ top: `${graph.nowTopPercent}%` }}
          />
          <span
            className={cx(
              "absolute right-1.5 -translate-y-1/2 rounded-sm bg-bg-sunken px-1",
              "text-caption font-medium text-fg tabular-nums",
            )}
            style={{ top: `${labelTop}%` }}
          >
            {speedLabel}
          </span>
        </>
      ) : null}
    </div>
  );
}
