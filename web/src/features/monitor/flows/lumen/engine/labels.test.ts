import { describe, expect, it } from "vite-plus/test";
import type { LumenRegion } from "../../../model/lumenMap";
import {
  EXPAND_SPAN_PX,
  labelCandidates,
  MAX_LABELS,
  MIN_SPAN_PX,
  MIN_VISIBLE,
  selectLabels,
  visibleCountsByRegion,
  type LabelCandidate,
} from "./labels";
import { fitViewport } from "./viewport";

const view = fitViewport(1000, 700);

function candidate(
  id: string,
  overrides: Partial<LabelCandidate> & { region?: Partial<LumenRegion> } = {},
): LabelCandidate {
  const { region: regionOverrides, ...rest } = overrides;
  const region: LumenRegion = {
    id,
    parentId: null,
    level: 0,
    name: id,
    hidden: false,
    centroid: { x: 0.5, y: 0.5 },
    extent: { minX: 0.4, minY: 0.4, maxX: 0.6, maxY: 0.6 },
    count: 100,
    ...regionOverrides,
  };
  return { region, spanPx: 200, visible: 60, x: 500, y: 350, ...rest };
}

/** Candidates spread over the canvas so they never collide. */
function spread(count: number): LabelCandidate[] {
  return Array.from({ length: count }, (_, i) =>
    candidate(`r${i}`, { x: 120 + (i % 5) * 190, y: 150 + Math.floor(i / 5) * 110 }),
  );
}

describe("selectLabels", () => {
  it("draws a name only when its region spans enough pixels and holds enough visible assets", () => {
    const labels = selectLabels(
      [
        candidate("wide"),
        candidate("narrow", { spanPx: MIN_SPAN_PX - 1, x: 200 }),
        candidate("sparse", { visible: MIN_VISIBLE - 1, x: 800 }),
        candidate("edge", { spanPx: MIN_SPAN_PX, visible: MIN_VISIBLE, x: 200, y: 600 }),
      ],
      view,
    );
    expect(labels.map((label) => label.id).sort()).toEqual(["edge", "wide"]);
  });

  it("draws at most nine names, the largest regions first", () => {
    const candidates = spread(14).map((c, i) => ({
      ...c,
      region: { ...c.region, count: 1000 - i },
    }));
    const labels = selectLabels(candidates, view);
    expect(labels).toHaveLength(MAX_LABELS);
    expect(labels.map((label) => label.id)).toEqual(
      expect.arrayContaining(["r0", "r1", "r2", "r3", "r4", "r5", "r6", "r7", "r8"]),
    );
  });

  it("lets the larger region win when two names would overlap", () => {
    const labels = selectLabels(
      [
        candidate("small", { region: { count: 50 }, x: 500, y: 350 }),
        candidate("large", { region: { count: 400 }, x: 510, y: 355 }),
      ],
      view,
    );
    expect(labels.map((label) => label.id)).toEqual(["large"]);
  });

  it("never draws an unnamed or hidden region", () => {
    const labels = selectLabels(
      [
        candidate("unnamed", { region: { name: null }, x: 200 }),
        candidate("hidden", { region: { hidden: true }, x: 600 }),
        candidate("shown", { x: 400, y: 500 }),
      ],
      view,
    );
    // The candidate list normally excludes them already; the selector must not rely on it.
    expect(labels.map((label) => label.id)).not.toContain("hidden");
    expect(labels.every((label) => label.text.length > 0)).toBe(true);
  });

  it("holds still: a shown name survives a small loss of size, a hidden one does not appear early", () => {
    const slightlyUnder = candidate("a", { spanPx: MIN_SPAN_PX - 8, visible: MIN_VISIBLE - 2 });
    expect(selectLabels([slightlyUnder], view)).toHaveLength(0);
    expect(selectLabels([slightlyUnder], view, { previous: new Set(["a"]) })).toHaveLength(1);
    const wellUnder = candidate("a", { spanPx: MIN_SPAN_PX * 0.5, visible: MIN_VISIBLE * 0.5 });
    expect(selectLabels([wellUnder], view, { previous: new Set(["a"]) })).toHaveLength(0);
  });

  it("keeps the same names for the same camera", () => {
    const candidates = spread(12);
    const first = selectLabels(candidates, view);
    const second = selectLabels(candidates, view, { previous: new Set(first.map((l) => l.id)) });
    expect(second.map((l) => l.id)).toEqual(first.map((l) => l.id));
    expect(second.map((l) => [l.x, l.y])).toEqual(first.map((l) => [l.x, l.y]));
  });

  it("prefers a name that is already shown over a new, larger one when they collide", () => {
    const labels = selectLabels(
      [
        candidate("shown", { region: { count: 50 } }),
        candidate("new", { region: { count: 900 }, x: 505 }),
      ],
      view,
      { previous: new Set(["shown"]) },
    );
    expect(labels.map((label) => label.id)).toEqual(["shown"]);
  });

  it("gives a wide parent way to its named children, and shows the parent otherwise", () => {
    const parent = candidate("parent", { spanPx: EXPAND_SPAN_PX + 100, x: 500, y: 300 });
    const kids = [
      candidate("kid-1", { region: { parentId: "parent", level: 1 }, x: 250, y: 450 }),
      candidate("kid-2", { region: { parentId: "parent", level: 1 }, x: 750, y: 450 }),
    ];
    expect(
      selectLabels([parent, ...kids], view)
        .map((l) => l.id)
        .sort(),
    ).toEqual(["kid-1", "kid-2"]);
    const smallParent = { ...parent, spanPx: EXPAND_SPAN_PX - 100 };
    expect(selectLabels([smallParent, ...kids], view).map((l) => l.id)).toEqual(["parent"]);
  });

  it("keeps names inside the canvas, clear of the bar and the sentence", () => {
    const [label] = selectLabels([candidate("edge", { x: 5, y: 2 })], view);
    expect(label.x).toBeGreaterThan(10);
    expect(label.y).toBeGreaterThanOrEqual(52);
  });
});

describe("label candidates", () => {
  const regions: LumenRegion[] = [
    {
      id: "a",
      parentId: null,
      level: 0,
      name: "Alpha",
      hidden: false,
      centroid: { x: 0.5, y: 0.5 },
      extent: { minX: 0.3, minY: 0.4, maxX: 0.7, maxY: 0.6 },
      count: 10,
    },
    {
      ...({} as LumenRegion),
      id: "b",
      parentId: null,
      level: 0,
      name: null,
      hidden: false,
      centroid: { x: 0, y: 0 },
      extent: { minX: 0, minY: 0, maxX: 0.1, maxY: 0.1 },
      count: 3,
    },
  ];

  it("measures the span on screen from the longer side of the extent", () => {
    const [only] = labelCandidates(regions, view, new Map([["a", 33]]));
    expect(only.region.id).toBe("a");
    expect(only.spanPx).toBeCloseTo(0.4 * view.scale);
    expect(only.visible).toBe(33);
    expect(only.x).toBeCloseTo(500);
  });

  it("counts a region's visible assets including those of its children, and nothing outside the view", () => {
    const ids = ["parent", "child"];
    const counts = visibleCountsByRegion(
      [0.5, 0.5, 0.5, 9],
      [0.5, 0.5, 0.5, 9],
      [1, 1, 0, 1],
      ids,
      [-1, 0],
      view,
    );
    expect(counts.get("child")).toBe(2);
    expect(counts.get("parent")).toBe(3);
  });
});
