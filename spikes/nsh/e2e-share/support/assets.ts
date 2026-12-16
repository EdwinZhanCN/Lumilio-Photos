// The probe's stand-in for web/e2e/support/assets.ts: uniqueJpeg only (the
// probe has no pinned asset profile).
import { readFileSync } from "node:fs";

export function uniqueJpeg(sourcePath: string, markerText: string): Buffer {
  const source = readFileSync(sourcePath);
  const endOfImage = source.lastIndexOf(Buffer.from([0xff, 0xd9]));
  if (endOfImage < 0) throw new Error(`${sourcePath} is not a JPEG`);
  const marker = Buffer.from(markerText, "utf8");
  const markerLength = marker.length + 2;
  return Buffer.concat([source.subarray(0, endOfImage), Buffer.from([0xff, 0xfe, markerLength >> 8, markerLength & 0xff]), marker, source.subarray(endOfImage)]);
}
