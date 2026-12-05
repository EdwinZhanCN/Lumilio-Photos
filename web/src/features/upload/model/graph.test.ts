import { describe, expect, it } from "vite-plus/test";
import { GRAPH_HEIGHT, buildGraph } from "./graph.ts";
import { createMeter, mergeSample, type TransferMeter } from "./transfer-meter.ts";

const withSamples = (samples: Array<[number, number]>, rate: number | null): TransferMeter => {
  let meter = createMeter();
  for (const [fraction, value] of samples)
    meter = { ...meter, ...mergeSample(meter, fraction, value) };
  return { ...meter, rate };
};

describe("buildGraph", () => {
  it("draws nothing before the first sample", () => {
    const graph = buildGraph(createMeter());
    expect(graph.area).toBe("");
    expect(graph.edge).toBe("");
  });

  it("closes the area down to the baseline", () => {
    const graph = buildGraph(
      withSamples(
        [
          [0, 10],
          [0.1, 20],
        ],
        20,
      ),
    );
    expect(graph.edge.startsWith("M")).toBe(true);
    expect(graph.area.endsWith("Z")).toBe(true);
    expect(graph.area).toContain(` ${GRAPH_HEIGHT} `);
  });

  it("puts the fastest moment highest and the speed now at its own height", () => {
    const meter = withSamples(
      [
        [0, 100],
        [0.5, 50],
      ],
      50,
    );
    const graph = buildGraph(meter);
    // Half the peak sits lower on the page than the peak.
    expect(graph.nowTopPercent).toBeGreaterThan(10);
    expect(graph.nowTopPercent).toBeLessThan(100);
    const fast = buildGraph(
      withSamples(
        [
          [0, 100],
          [0.5, 50],
        ],
        100,
      ),
    );
    expect(fast.nowTopPercent).toBeLessThan(graph.nowTopPercent);
  });

  it("rests on the baseline when nothing has moved", () => {
    const graph = buildGraph(withSamples([[0, 0]], 0));
    expect(graph.nowTopPercent).toBe(100);
  });
});
