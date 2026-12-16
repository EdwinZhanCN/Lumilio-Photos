import { describe, expect, test as it } from "nsh/test";
import {
  GRAPH_BUCKETS,
  MIN_SAMPLES_FOR_ESTIMATE,
  bucketIndex,
  bucketRates,
  createMeter,
  elapsedMs,
  estimateTimeLeft,
  instantRate,
  mergeSample,
  pauseMeter,
  recordSample,
  resumeMeter,
  roundTimeLeft,
  shouldSample,
  smoothRate,
  type TransferMeter,
} from "./transfer-meter";

const MB = 1024 * 1024;

describe("sampling", () => {
  it("samples at most four times a second", () => {
    expect(shouldSample(null, 0)).toBe(true);
    expect(shouldSample(1000, 1100)).toBe(false);
    expect(shouldSample(1000, 1250)).toBe(true);
  });

  it("returns the same meter when a sample is not yet due", () => {
    const first = recordSample(createMeter(), { now: 0, sentBytes: 0, fraction: 0 });
    const early = recordSample(first, { now: 100, sentBytes: MB, fraction: 0.1 });
    expect(early).toBe(first);
  });

  it("measures throughput between samples and never below zero", () => {
    expect(instantRate({ at: 0, bytes: 0 }, { at: 500, bytes: 50 * MB })).toBe(100 * MB);
    expect(instantRate({ at: 0, bytes: 10 }, { at: 500, bytes: 5 })).toBe(0);
    expect(instantRate({ at: 500, bytes: 0 }, { at: 500, bytes: 5 })).toBe(0);
  });
});

describe("smoothing", () => {
  it("takes the first reading as it is and then moves toward new ones", () => {
    expect(smoothRate(null, 100)).toBe(100);
    expect(smoothRate(100, 200, 0.5)).toBe(150);
    expect(smoothRate(100, 100)).toBe(100);
  });
});

describe("graph buckets", () => {
  it("maps progress to a bucket and clamps the ends", () => {
    expect(bucketIndex(0)).toBe(0);
    expect(bucketIndex(0.5)).toBe(GRAPH_BUCKETS / 2);
    expect(bucketIndex(1)).toBe(GRAPH_BUCKETS - 1);
    expect(bucketIndex(-3)).toBe(0);
    expect(bucketIndex(Number.NaN)).toBe(0);
  });

  it("keeps the mean of several readings in one bucket", () => {
    let meter: TransferMeter = createMeter();
    meter = { ...meter, ...mergeSample(meter, 0, 100) };
    meter = { ...meter, ...mergeSample(meter, 0, 300) };
    expect(bucketRates(meter)).toEqual([200]);
  });

  it("fills buckets that progress jumped over so the area stays continuous", () => {
    const meter = createMeter();
    const merged = mergeSample(meter, 5 / GRAPH_BUCKETS, 80);
    expect(merged.highest).toBe(5);
    expect(bucketRates({ ...meter, ...merged })).toEqual([80, 80, 80, 80, 80, 80]);
  });

  it("does not move the highest bucket backwards", () => {
    let meter: TransferMeter = createMeter();
    meter = { ...meter, ...mergeSample(meter, 0.5, 10) };
    const high = meter.highest;
    meter = { ...meter, ...mergeSample(meter, 0.1, 20) };
    expect(meter.highest).toBe(high);
  });

  it("does not mutate the previous meter", () => {
    const meter = createMeter();
    mergeSample(meter, 0.5, 10);
    expect(meter.counts.every((count) => count === 0)).toBe(true);
  });
});

describe("recording a transfer", () => {
  it("builds a smoothed rate, samples, and graph from readings", () => {
    let meter = createMeter();
    meter = recordSample(meter, { now: 0, sentBytes: 0, fraction: 0 });
    for (let step = 1; step <= 4; step++) {
      meter = recordSample(meter, {
        now: step * 250,
        sentBytes: step * 25 * MB,
        fraction: step / 10,
      });
    }
    expect(meter.samples).toBe(4);
    // nsh/test has no toBeCloseTo: Jest's precision 0 (within 0.5) by hand.
    expect(Math.abs(meter.rate! - 100 * MB)).toBeLessThan(0.5);
    expect(bucketRates(meter).length).toBeGreaterThan(0);
  });

  it("leaves a pause out of the graph and the elapsed time", () => {
    let meter = createMeter();
    meter = recordSample(meter, { now: 0, sentBytes: 0, fraction: 0 });
    meter = recordSample(meter, { now: 1000, sentBytes: 100 * MB, fraction: 0.5 });
    meter = pauseMeter(meter, 1000);
    const paused = recordSample(meter, { now: 9000, sentBytes: 100 * MB, fraction: 0.5 });
    expect(paused).toBe(meter);
    expect(elapsedMs(meter, 9000)).toBe(1000);

    meter = resumeMeter(meter, 9000);
    expect(meter.pausedMs).toBe(8000);
    meter = recordSample(meter, { now: 9250, sentBytes: 125 * MB, fraction: 0.6 });
    expect(meter.rate).toBeGreaterThan(90 * MB);
    expect(elapsedMs(meter, 9250)).toBe(1250);
  });
});

describe("time left", () => {
  it("rounds into bands a person can read", () => {
    expect(roundTimeLeft(3)).toEqual({ unit: "moment" });
    expect(roundTimeLeft(41)).toEqual({ unit: "seconds", value: 40 });
    expect(roundTimeLeft(9)).toEqual({ unit: "seconds", value: 10 });
    expect(roundTimeLeft(54)).toEqual({ unit: "seconds", value: 55 });
    expect(roundTimeLeft(70)).toEqual({ unit: "minutes", value: 1 });
    expect(roundTimeLeft(7 * 60 + 20)).toEqual({ unit: "minutes", value: 7 });
    expect(roundTimeLeft(23 * 60)).toEqual({ unit: "minutes", value: 25 });
    expect(roundTimeLeft(58 * 60)).toEqual({ unit: "hours", value: 1 });
    expect(roundTimeLeft(5 * 3600 + 600)).toEqual({ unit: "hours", value: 5 });
  });

  it("is hidden until there are enough samples, a rate, and something left", () => {
    const rate = 10 * MB;
    expect(estimateTimeLeft({ rate, samples: MIN_SAMPLES_FOR_ESTIMATE - 1 }, 400 * MB)).toBeNull();
    expect(estimateTimeLeft({ rate: null, samples: 20 }, 400 * MB)).toBeNull();
    expect(estimateTimeLeft({ rate: 0, samples: 20 }, 400 * MB)).toBeNull();
    expect(estimateTimeLeft({ rate, samples: 20 }, 0)).toBeNull();
    expect(estimateTimeLeft({ rate, samples: 20 }, 400 * MB)).toEqual({
      unit: "seconds",
      value: 40,
    });
  });
});
