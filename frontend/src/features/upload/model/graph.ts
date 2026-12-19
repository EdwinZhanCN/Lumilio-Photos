import { bucketRates, type TransferMeter } from "./transfer-meter";

/** The graph's height in points; its headroom is measured against it. */
export const GRAPH_HEIGHT = 72;
/** Points of headroom above the peak, so the edge never touches the frame. */
const HEADROOM = 10;
/** The speed-now label stays this far (a share of the height) from the top and bottom edges. */
const LABEL_MARGIN = 0.14;

/** One point of the speed record: where along the job it was, and how fast. */
export interface GraphRow {
  /** The middle of its bucket, from 0 (the start of the job) to `span` (its end). */
  x: number;
  /** Mean throughput in bytes a second while the job was there. */
  rate: number;
}

/** What the tray's plot draws, in the plot's own units. */
export interface GraphData {
  /** One row per bucket filled so far; empty before the first sample. */
  rows: GraphRow[];
  /** The x domain's end: the whole job, so the record fills from the left as it completes. */
  span: number;
  /** The y domain's end: the fastest moment (or the speed now, if faster) with headroom above it. */
  top: number;
  /** The speed now in bytes a second, where its hairline goes; 0 before a rate exists. */
  now: number;
  /** Where the speed-now label is centred on the y scale: on the hairline, kept clear of the edges. */
  labelAt: number;
}

/**
 * The speed record for a plot: width is progress, height is throughput scaled
 * to the fastest moment (or the speed now if that is higher), so a flat top
 * means steady and a dip shows where it slowed.
 */
export function buildGraph(meter: TransferMeter): GraphData {
  const rates = bucketRates(meter);
  const now = meter.rate ?? 0;
  const peak = Math.max(now, ...rates, 0);
  // The peak sits HEADROOM points below the top of a GRAPH_HEIGHT-point frame.
  const top = peak > 0 ? (peak * GRAPH_HEIGHT) / (GRAPH_HEIGHT - HEADROOM) : 1;
  const labelAt = Math.min(top * (1 - LABEL_MARGIN), Math.max(top * LABEL_MARGIN, now));
  return {
    rows: rates.map((rate, i) => ({ x: i + 0.5, rate })),
    span: meter.sums.length,
    top,
    now,
    labelAt,
  };
}
