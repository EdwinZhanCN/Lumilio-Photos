import { describe, expect, it } from "vite-plus/test";
import { generateFixture } from "../flows/lumen/fixture/generateFixture";
import { regionsMatching, subjectRegions, withDescendants } from "./lumenMap";

describe("subject regions", () => {
  const { regions } = generateFixture({ total: 600 });

  it("offers named top-level regions only, largest first, at most nine", () => {
    const subjects = subjectRegions(regions);
    expect(subjects.every((region) => region.level === 0 && region.name)).toBe(true);
    expect(subjects.map((region) => region.count)).toEqual(
      [...subjects.map((region) => region.count)].sort((a, b) => b - a),
    );
    expect(subjectRegions(regions, 2)).toHaveLength(2);
  });

  it("leaves out a hidden or unnamed region", () => {
    const changed = regions.map((region, i) =>
      i === 0 ? { ...region, hidden: true } : i === 1 ? { ...region, name: null } : region,
    );
    const ids = subjectRegions(changed).map((region) => region.id);
    expect(ids).not.toContain(regions[0].id);
    expect(ids).not.toContain(regions[1].id);
  });

  it("lights a region with its children", () => {
    const parent = regions.find((region) => region.level === 0)!;
    const lit = withDescendants(regions, [parent.id]);
    const children = regions.filter((region) => region.parentId === parent.id);
    expect(children.length).toBeGreaterThan(0);
    for (const child of children) expect(lit.has(child.id)).toBe(true);
  });

  it("matches a search against names, ignoring case, and lights the descendants", () => {
    const parent = regions.find((region) => region.level === 0)!;
    const lit = regionsMatching(regions, `  ${parent.name!.toUpperCase().slice(0, 4)} `);
    expect(lit.has(parent.id)).toBe(true);
    expect(regionsMatching(regions, "no such subject")).toEqual(new Set());
    expect(regionsMatching(regions, "   ")).toEqual(new Set());
  });
});
