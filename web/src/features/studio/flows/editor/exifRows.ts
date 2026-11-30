export type ExifRowKey =
  | "camera"
  | "lens"
  | "iso"
  | "aperture"
  | "shutter"
  | "focalLength"
  | "captured";

export type AssetExifRow = { key: ExifRowKey; value: string };

function getExifValue(exif: Record<string, unknown>, keys: string[]): string | undefined {
  for (const key of keys) {
    const value = exif[key];
    if (value === null || value === undefined || value === "") continue;
    if (Array.isArray(value)) return value.join(", ");
    if (typeof value === "string") return value;
    if (typeof value === "number" || typeof value === "boolean") return String(value);
    return JSON.stringify(value) ?? "";
  }
  return undefined;
}

const FIELDS: Array<[ExifRowKey, string[]]> = [
  ["camera", ["Model", "CameraModelName", "Make", "EXIF:Model", "Exif.Image.Model"]],
  ["lens", ["LensModel", "Lens", "EXIF:LensModel", "Exif.Photo.LensModel"]],
  ["iso", ["ISO", "Exif.Photo.ISOSpeedRatings", "EXIF:ISO"]],
  ["aperture", ["Aperture", "FNumber", "EXIF:FNumber", "Exif.Photo.FNumber"]],
  ["shutter", ["ShutterSpeed", "ExposureTime", "EXIF:ExposureTime", "Exif.Photo.ExposureTime"]],
  ["focalLength", ["FocalLength", "EXIF:FocalLength", "Exif.Photo.FocalLength"]],
  [
    "captured",
    ["DateTimeOriginal", "CreateDate", "EXIF:DateTimeOriginal", "Exif.Photo.DateTimeOriginal"],
  ],
];

/** The capture facts the Info view shows, in reading order; absent ones are left out. */
export function filterExifRows(exif: Record<string, unknown> | null): AssetExifRow[] {
  if (!exif) return [];
  return FIELDS.flatMap(([key, keys]) => {
    const value = getExifValue(exif, keys);
    return value ? [{ key, value }] : [];
  });
}
