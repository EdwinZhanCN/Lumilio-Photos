import { expect, test } from "nsh/test";
import { exportSource } from "./exportSource";

const source = (mime_type: string) => exportSource({ asset_id: "a1", mime_type });

test("an export reads the original, or the Server's PNG of a format it cannot decode itself", () => {
  for (const type of ["image/jpeg", "image/png", "image/webp", "image/gif", "image/bmp"]) expect(source(type).includes("/api/v1/assets/a1/original")).toBe(true);
  for (const type of ["image/heic", "image/heif", "image/avif", "image/jxl", "image/tiff"]) expect(source(type).includes("/api/v1/assets/a1/export?format=png")).toBe(true);
});
