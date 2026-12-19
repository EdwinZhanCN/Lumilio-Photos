// Copied from web/src/features/studio/modules/frame/frameExif.ts (contract 1).
// Pure EXIF extraction and display formatting for frame templates.

export interface FrameExif {
  make?: string;
  model?: string;
  lensModel?: string;
  focalLength?: string;
  aperture?: string;
  shutter?: string;
  iso?: string;
  dateTime?: string;
}

type RawExif = Record<string, unknown> | null | undefined;

function firstValue(exif: RawExif, keys: string[]): unknown {
  if (!exif) return undefined;
  for (const key of keys) {
    const value = exif[key];
    if (value === null || value === undefined || value === "") continue;
    return value;
  }
  return undefined;
}

function scalarToString(value: unknown): string | undefined {
  if (typeof value === "string") return value.trim() || undefined;
  if (typeof value === "number" || typeof value === "boolean") return String(value);
  return undefined;
}

function firstString(exif: RawExif, keys: string[]): string | undefined {
  const value = firstValue(exif, keys);
  if (value === undefined) return undefined;
  if (Array.isArray(value)) {
    const joined = value.map((v) => scalarToString(v) ?? "").filter(Boolean).join(", ");
    return joined || undefined;
  }
  return scalarToString(value);
}

function toNumber(value: unknown): number | undefined {
  if (typeof value === "number") return Number.isFinite(value) ? value : undefined;
  if (typeof value === "string") {
    const match = value.match(/-?\d+(\.\d+)?/);
    if (match) {
      const n = Number(match[0]);
      return Number.isFinite(n) ? n : undefined;
    }
  }
  return undefined;
}

function trimDecimal(n: number, maxFractionDigits = 1): string {
  const rounded = Math.round(n * 10 ** maxFractionDigits) / 10 ** maxFractionDigits;
  return String(rounded);
}

function formatFocalLength(value: unknown): string | undefined {
  const n = toNumber(value);
  if (n === undefined || n <= 0) return undefined;
  return `${trimDecimal(n)}mm`;
}

function formatAperture(value: unknown): string | undefined {
  const n = toNumber(value);
  if (n === undefined || n <= 0) return undefined;
  return `f/${trimDecimal(n, 1)}`;
}

function secondsToShutter(seconds: number): string {
  if (seconds >= 1) return `${trimDecimal(seconds, 1)}s`;
  const denom = Math.round(1 / seconds);
  return `1/${denom}s`;
}

function formatShutter(value: unknown): string | undefined {
  if (typeof value === "string") {
    const trimmed = value.trim();
    if (/^\d+\/\d+$/.test(trimmed)) return `${trimmed}s`;
    const n = toNumber(trimmed);
    if (n === undefined || n <= 0) return undefined;
    return secondsToShutter(n);
  }
  const n = toNumber(value);
  if (n === undefined || n <= 0) return undefined;
  return secondsToShutter(n);
}

function formatIso(value: unknown): string | undefined {
  const n = toNumber(value);
  if (n === undefined || n <= 0) return undefined;
  return `ISO ${Math.round(n)}`;
}

function formatDateTime(value: unknown): string | undefined {
  if (typeof value !== "string") return undefined;
  const match = value.trim().match(/^(\d{4}):(\d{2}):(\d{2})[ T](\d{2}:\d{2}:\d{2})/);
  if (!match) return value.trim() || undefined;
  return `${match[1]}-${match[2]}-${match[3]} ${match[4]}`;
}

export function extractFrameExif(exif: RawExif): FrameExif {
  return {
    make: firstString(exif, ["Make", "EXIF:Make", "Exif.Image.Make"]),
    model: firstString(exif, ["Model", "CameraModelName", "EXIF:Model", "Exif.Image.Model"]),
    lensModel: firstString(exif, ["LensModel", "Lens", "EXIF:LensModel", "Exif.Photo.LensModel"]),
    focalLength: formatFocalLength(firstValue(exif, ["FocalLength", "EXIF:FocalLength", "Exif.Photo.FocalLength"])),
    aperture: formatAperture(firstValue(exif, ["FNumber", "Aperture", "EXIF:FNumber", "Exif.Photo.FNumber"])),
    shutter: formatShutter(
      firstValue(exif, ["ExposureTime", "ShutterSpeed", "ShutterSpeedValue", "EXIF:ExposureTime", "Exif.Photo.ExposureTime"]),
    ),
    iso: formatIso(firstValue(exif, ["ISO", "ISOSpeed", "ISOSpeedRatings", "EXIF:ISO", "Exif.Photo.ISOSpeedRatings"])),
    dateTime: formatDateTime(
      firstValue(exif, ["DateTimeOriginal", "CreateDate", "EXIF:DateTimeOriginal", "Exif.Photo.DateTimeOriginal"]),
    ),
  };
}

export function shootingParams(exif: FrameExif): string[] {
  return [exif.focalLength, exif.aperture, exif.shutter, exif.iso].filter((v): v is string => Boolean(v));
}

export function cameraLabel(exif: FrameExif): string | undefined {
  return exif.model ?? exif.make;
}

export function hasSufficientExif(exif: FrameExif): boolean {
  return Boolean(cameraLabel(exif)) && shootingParams(exif).length >= 1;
}

export type ExifField = "focal" | "aperture" | "shutter" | "iso";

const FIELD_DISPLAY: Record<ExifField, (exif: FrameExif) => string | undefined> = {
  focal: (exif) => exif.focalLength,
  aperture: (exif) => exif.aperture,
  shutter: (exif) => exif.shutter,
  iso: (exif) => exif.iso,
};

const FIELD_BARE: Record<ExifField, (exif: FrameExif) => string | undefined> = {
  focal: (exif) => exif.focalLength,
  aperture: (exif) => exif.aperture,
  shutter: (exif) => exif.shutter,
  iso: (exif) => exif.iso?.replace(/^ISO\s*/i, ""),
};

const FIELD_LABEL: Record<ExifField, string> = {
  focal: "Focal",
  aperture: "Aperture",
  shutter: "Shutter",
  iso: "ISO",
};

export type FormatExifOptions = {
  labeled?: boolean;
  separator?: string;
};

export function formatExifLine(exif: FrameExif, fields: readonly ExifField[], options: FormatExifOptions = {}): string {
  const { labeled = false, separator } = options;
  const parts = fields
    .map((field) => {
      if (!labeled) return FIELD_DISPLAY[field](exif);
      const value = FIELD_BARE[field](exif);
      return value ? `${FIELD_LABEL[field]} | ${value}` : undefined;
    })
    .filter((part): part is string => Boolean(part));
  return parts.join(separator ?? (labeled ? "       " : "   |   "));
}

export function captureDate(exif: FrameExif): string {
  const raw = exif.dateTime;
  if (!raw) return "";
  const match = /^(\d{4})-(\d{2})-(\d{2})/.exec(raw);
  return match ? `${match[1]}.${match[2]}.${match[3]}` : "";
}

export function resolveTextTokens(template: string, exif: FrameExif): string {
  return template.replace(/\{(\w+)\}/g, (_match, token: string) => {
    switch (token) {
      case "camera_model":
        return exif.model ?? "";
      case "camera_make":
        return exif.make ?? "";
      case "lens_model":
        return exif.lensModel ?? "";
      case "date":
        return captureDate(exif);
      default:
        return "";
    }
  });
}
