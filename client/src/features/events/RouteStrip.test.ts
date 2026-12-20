// web/'s route projection: true shape, centred in the strip; repeats collapse.
import { expect, test } from "nsh/test";
import { distinctPoints, project } from "./RouteStrip";

test("a route is centred in the strip and keeps its shape", () => {
  // Near the equator a degree is nearly square (longitude × cos 0.5°): 88
  // points tall (120 − 2·16), centred in 400.
  const xy = project(
    [
      { lat: 0, lng: 0 },
      { lat: 1, lng: 1 },
    ],
    400,
  ).map(([x, y]) => [Math.round(x * 10) / 10, Math.round(y * 10) / 10]);
  expect(xy).toEqual([
    [156, 104],
    [244, 16],
  ]);
});

test("consecutive repeats of a place are one point", () => {
  const points = [
    { lat: 1, lng: 1 },
    { lat: 1, lng: 1 },
    { lat: 2, lng: 2 },
    { lat: 1, lng: 1 },
  ];
  expect(distinctPoints(points)).toEqual([
    { lat: 1, lng: 1 },
    { lat: 2, lng: 2 },
    { lat: 1, lng: 1 },
  ]);
});
