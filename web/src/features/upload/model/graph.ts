import { bucketRates, type TransferMeter } from "./transfer-meter.ts";

export const GRAPH_WIDTH = 240;
export const GRAPH_HEIGHT = 72;
/** Headroom above the peak so the edge never touches the frame. */
const HEADROOM = 10;

export interface GraphShape {
  /** Closed path for the area under the edge; empty before any sample. */
  area: string;
  /** Open path along the top edge; empty before any sample. */
  edge: string;
  /** Where the hairline for the speed now sits, as a percentage from the top. */
  nowTopPercent: number;
}

function y(rate: number, peak: number): number {
  const share = peak > 0 ? Math.min(1, rate / peak) : 0;
  return GRAPH_HEIGHT - share * (GRAPH_HEIGHT - HEADROOM);
}

/**
 * The speed record as SVG paths in a 240 by 72 box. Width is progress, height
 * is throughput scaled to the fastest moment (or the speed now if that is
 * higher), so a flat top means steady and a dip shows where it slowed.
 */
export function buildGraph(meter: TransferMeter): GraphShape {
  const rates = bucketRates(meter);
  const now = meter.rate ?? 0;
  const peak = Math.max(now, ...rates, 0);
  const nowTopPercent = (y(now, peak) / GRAPH_HEIGHT) * 100;
  if (rates.length === 0) return { area: "", edge: "", nowTopPercent };

  const bucketWidth = GRAPH_WIDTH / meter.sums.length;
  const points = rates.map((rate, i) => [(i + 0.5) * bucketWidth, y(rate, peak)] as const);
  const edge = points
    .map(([x, py], i) => `${i === 0 ? "M" : "L"}${x.toFixed(1)} ${py.toFixed(1)}`)
    .join(" ");
  const first = points[0]![0].toFixed(1);
  const last = points[points.length - 1]![0].toFixed(1);
  return {
    edge,
    area: `${edge} L${last} ${GRAPH_HEIGHT} L${first} ${GRAPH_HEIGHT} Z`,
    nowTopPercent,
  };
}
