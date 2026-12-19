/**
 * Pure transfer arithmetic behind the upload tray's graph and its sentences:
 * sampling, smoothing, the graph's progress buckets, and a rounded time left.
 * Nothing here reads a clock or React; callers pass `now` in milliseconds.
 */

/** The graph has one bucket per slice of the job's progress. */
export const GRAPH_BUCKETS = 240;
/** Throughput is sampled at most four times a second. */
export const SAMPLE_INTERVAL_MS = 250;
/** Weight of the newest sample in the exponential moving average. */
export const SMOOTHING_ALPHA = 0.3;
/** A time left is not offered until this many samples (about two seconds) exist. */
export const MIN_SAMPLES_FOR_ESTIMATE = 8;

export interface TransferMeter {
  /** First moment the job was measured; `null` before any sample. */
  startedAt: number | null;
  /** Moment and cumulative bytes sent at the last sample. */
  lastAt: number | null;
  lastBytes: number;
  /** Smoothed throughput in bytes a second; `null` until a rate exists. */
  rate: number | null;
  /** Rate samples taken so far. */
  samples: number;
  /** Graph buckets: the running sum and count of rates by progress fraction. */
  sums: number[];
  counts: number[];
  /** Highest bucket index that holds a value, or -1. */
  highest: number;
  /** While paused: when the pause began. Paused time is not transfer time. */
  pausedAt: number | null;
  pausedMs: number;
}

export function createMeter(): TransferMeter {
  return {
    startedAt: null,
    lastAt: null,
    lastBytes: 0,
    rate: null,
    samples: 0,
    sums: Array.from({ length: GRAPH_BUCKETS }, () => 0),
    counts: Array.from({ length: GRAPH_BUCKETS }, () => 0),
    highest: -1,
    pausedAt: null,
    pausedMs: 0,
  };
}

/** Whether enough time has passed since the last sample to take another. */
export function shouldSample(lastAt: number | null, now: number): boolean {
  return lastAt === null || now - lastAt >= SAMPLE_INTERVAL_MS;
}

/** Bytes a second between two cumulative readings; never negative. */
export function instantRate(
  previous: { at: number; bytes: number },
  next: { at: number; bytes: number },
): number {
  const seconds = (next.at - previous.at) / 1000;
  if (seconds <= 0) return 0;
  return Math.max(0, next.bytes - previous.bytes) / seconds;
}

/** Exponential moving average; the first reading is taken as it is. */
export function smoothRate(
  previous: number | null,
  reading: number,
  alpha: number = SMOOTHING_ALPHA,
): number {
  if (previous === null) return reading;
  return alpha * reading + (1 - alpha) * previous;
}

/** The bucket a progress fraction belongs to. */
export function bucketIndex(fraction: number, buckets: number = GRAPH_BUCKETS): number {
  const clamped = Math.min(1, Math.max(0, Number.isFinite(fraction) ? fraction : 0));
  return Math.min(buckets - 1, Math.floor(clamped * buckets));
}

/**
 * Add one throughput reading at a progress fraction. A bucket that receives
 * several readings keeps their mean. When progress jumps over buckets that hold
 * nothing yet, they take this reading so the area stays continuous.
 */
export function mergeSample(
  meter: TransferMeter,
  fraction: number,
  rate: number,
): Pick<TransferMeter, "sums" | "counts" | "highest"> {
  const index = bucketIndex(fraction, meter.sums.length);
  const sums = meter.sums.slice();
  const counts = meter.counts.slice();
  for (let i = meter.highest + 1; i < index; i++) {
    sums[i] = rate;
    counts[i] = 1;
  }
  sums[index] = (sums[index] ?? 0) + rate;
  counts[index] = (counts[index] ?? 0) + 1;
  return { sums, counts, highest: Math.max(meter.highest, index) };
}

/** Mean rate per bucket up to the highest one filled. */
export function bucketRates(meter: Pick<TransferMeter, "sums" | "counts" | "highest">): number[] {
  const rates: number[] = [];
  for (let i = 0; i <= meter.highest; i++) {
    const count = meter.counts[i] ?? 0;
    rates.push(count > 0 ? (meter.sums[i] ?? 0) / count : 0);
  }
  return rates;
}

export interface MeterReading {
  now: number;
  /** Cumulative bytes sent so far (duplicates that were skipped are not sent). */
  sentBytes: number;
  /** How much of the job is resolved, 0 to 1. */
  fraction: number;
}

/**
 * Take a sample when one is due. Returns the same meter when it is not, so a
 * caller that stores the result re-renders only when a new sample arrives.
 */
export function recordSample(meter: TransferMeter, reading: MeterReading): TransferMeter {
  if (meter.pausedAt !== null) return meter;
  if (meter.lastAt === null || meter.startedAt === null) {
    return {
      ...meter,
      startedAt: reading.now,
      lastAt: reading.now,
      lastBytes: reading.sentBytes,
    };
  }
  if (!shouldSample(meter.lastAt, reading.now)) return meter;

  const measured = instantRate(
    { at: meter.lastAt, bytes: meter.lastBytes },
    { at: reading.now, bytes: reading.sentBytes },
  );
  const rate = smoothRate(meter.rate, measured);
  return {
    ...meter,
    ...mergeSample(meter, reading.fraction, rate),
    lastAt: reading.now,
    lastBytes: reading.sentBytes,
    rate,
    samples: meter.samples + 1,
  };
}

/** Stop measuring: the time that follows is not transfer time. */
export function pauseMeter(meter: TransferMeter, now: number): TransferMeter {
  if (meter.pausedAt !== null) return meter;
  return { ...meter, pausedAt: now };
}

/** Resume measuring without counting the pause as a stall in the graph. */
export function resumeMeter(meter: TransferMeter, now: number): TransferMeter {
  if (meter.pausedAt === null) return meter;
  return {
    ...meter,
    pausedAt: null,
    pausedMs: meter.pausedMs + (now - meter.pausedAt),
    lastAt: meter.lastAt === null ? null : now,
  };
}

/** Milliseconds spent transferring, leaving out any time paused. */
export function elapsedMs(meter: TransferMeter, now: number): number {
  if (meter.startedAt === null) return 0;
  const ongoingPause = meter.pausedAt === null ? 0 : now - meter.pausedAt;
  return Math.max(0, now - meter.startedAt - meter.pausedMs - ongoingPause);
}

export type TimeLeft =
  | { unit: "moment" }
  | { unit: "seconds" | "minutes" | "hours"; value: number };

/**
 * Round a remaining time to a band a person can read without watching it
 * change: a few seconds, then fives of seconds, whole minutes, fives of
 * minutes, whole hours.
 */
export function roundTimeLeft(seconds: number): TimeLeft {
  if (seconds < 8) return { unit: "moment" };
  if (seconds < 55) return { unit: "seconds", value: Math.max(10, Math.round(seconds / 5) * 5) };
  const minutes = seconds / 60;
  if (minutes < 10) return { unit: "minutes", value: Math.max(1, Math.round(minutes)) };
  if (minutes < 58) return { unit: "minutes", value: Math.round(minutes / 5) * 5 };
  return { unit: "hours", value: Math.max(1, Math.round(minutes / 60)) };
}

/**
 * The rounded time left, or `null` while there is not yet enough to say: too
 * few samples, no throughput, or nothing left to send.
 */
export function estimateTimeLeft(
  meter: Pick<TransferMeter, "rate" | "samples">,
  remainingBytes: number,
): TimeLeft | null {
  if (meter.samples < MIN_SAMPLES_FOR_ESTIMATE) return null;
  if (meter.rate === null || meter.rate <= 0) return null;
  if (remainingBytes <= 0) return null;
  return roundTimeLeft(remainingBytes / meter.rate);
}
