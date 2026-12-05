import { describe, expect, it } from "vite-plus/test";
import { normalizeViewportBBox } from "./useMapPhotoAssets";

describe("normalizeViewportBBox", () => {
  it("keeps standard in-range bounds unchanged", () => {
    expect(normalizeViewportBBox([-122.5, 37.7, -122.3, 37.9])).toEqual([
      -122.5, 37.7, -122.3, 37.9,
    ]);
  });

  it("wraps antimeridian-crossing east longitudes into [-180, 180]", () => {
    const [west, south, east, north] = normalizeViewportBBox([
      25.3125, -19.3111, 196.171875, 67.6761,
    ]);
    expect(west).toBeCloseTo(25.3125);
    expect(south).toBeCloseTo(-19.3111);
    expect(east).toBeCloseTo(-163.828125);
    expect(north).toBeCloseTo(67.6761);
  });

  it("wraps negative antimeridian-crossing west longitudes into [-180, 180]", () => {
    expect(normalizeViewportBBox([-195, 10, -150, 50])).toEqual([165, 10, -150, 50]);
  });

  it("clamps latitudes and full-world longitude spans", () => {
    expect(normalizeViewportBBox([-240, -95, 240, 95])).toEqual([-180, -90, 180, 90]);
  });
});
