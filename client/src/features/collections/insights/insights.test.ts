import { expect, test } from "nsh/test";
import { cameraRows, focalRows, hourRows, yearRows } from "./insights";

test("focal lengths: the eight most used, most first, none empty", () => {
  const buckets = [0, 24, 35, 50, 85, 105, 135, 200, 400, 600].map((focal_length, i) => ({ focal_length, count: focal_length === 0 ? 0 : i }));
  const rows = focalRows(buckets);
  expect(rows.length).toBe(8);
  expect(rows[0].key).toBe("600");
  expect(rows.map((row) => row.key)).not.toContain("0");
  expect(rows[0].name).toBe("600 mm");
});

test("bodies and lenses name an unknown camera or lens", () => {
  expect(
    cameraRows([
      { camera_model: "X100V", lens_model: "", count: 3 },
      { camera_model: "A7", lens_model: "FE 35", count: 0 },
    ]),
  ).toEqual([{ key: "X100V:", name: "X100V", qualifier: "Unknown", value: 3 }]);
});

test("hours run through the day; years run newest first", () => {
  expect(
    hourRows(
      [
        { value: 18, count: 2 },
        { value: 7, count: 1 },
        { value: 3, count: 0 },
      ],
      "en-US",
    ).map((row) => row.name),
  ).toEqual(["7 AM", "6 PM"]);
  expect(
    yearRows([
      { year: 2023, count: 4 },
      { year: 2025, count: 1 },
      { year: 2024, count: 0 },
    ]).map((row) => row.key),
  ).toEqual(["2025", "2023"]);
});
