import { describe, expect, test as it } from "nsh/test";
import { GRAPH_HEIGHT, buildGraph } from "./graph";
import { GRAPH_BUCKETS, createMeter, mergeSample, type TransferMeter } from "./transfer-meter";

const withSamples = (samples: Array<[number, number]>, rate: number | null): TransferMeter => {
  let meter = createMeter();
  for (const [fraction, value] of samples) meter = { ...meter, ...mergeSample(meter, fraction, value) };
  return { ...meter, rate };
};

describe("buildGraph", () => {
  it("draws nothing before the first sample", () => {
    const graph = buildGraph(createMeter());
    expect(graph.rows).toEqual([]);
    expect(graph.span).toBe(GRAPH_BUCKETS);
  });

  it("puts each bucket at its middle along the job, filling from the left", () => {
    const graph = buildGraph(
      withSamples(
        [
          [0, 10],
          [2.5 / GRAPH_BUCKETS, 20],
        ],
        20,
      ),
    );
    // Bucket 1 was jumped over and takes the reading after it, so the area stays continuous.
    expect(graph.rows).toEqual([
      { x: 0.5, rate: 10 },
      { x: 1.5, rate: 20 },
      { x: 2.5, rate: 20 },
    ]);
  });

  it("leaves headroom above the fastest moment", () => {
    const graph = buildGraph(
      withSamples(
        [
          [0, 100],
          [0.5, 50],
        ],
        50,
      ),
    );
    expect(graph.top).toBeGreaterThan(100);
    // The peak sits ten points below the top of the 72-point frame.
    expect(Math.round((100 / graph.top) * GRAPH_HEIGHT)).toBe(GRAPH_HEIGHT - 10);
    expect(graph.now).toBe(50);
    expect(graph.labelAt).toBe(50);
  });

  it("scales to the speed now when it is the fastest", () => {
    const graph = buildGraph(withSamples([[0, 100]], 400));
    expect(graph.top).toBeGreaterThan(400);
    // The label stays clear of the top edge.
    expect(graph.labelAt).toBeLessThan(graph.top * 0.9);
  });

  it("rests on the baseline when nothing has moved, its label clear of the bottom edge", () => {
    const graph = buildGraph(withSamples([[0, 0]], 0));
    expect(graph.rows).toEqual([{ x: 0.5, rate: 0 }]);
    expect(graph.now).toBe(0);
    expect(graph.top).toBeGreaterThan(0);
    expect(graph.labelAt).toBeGreaterThan(0);
  });
});
