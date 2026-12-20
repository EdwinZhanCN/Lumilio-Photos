// Engine-neutral relative time helpers (contract 5):
// uses Intl.RelativeTimeFormat when available and falls back to
// Intl.DateTimeFormat on QuickJS.

type RelUnit = "year" | "month" | "day" | "hour" | "minute" | "second";
const steps: Array<{ unit: RelUnit; seconds: number }> = [
  { unit: "year", seconds: 365 * 24 * 3600 },
  { unit: "month", seconds: 30 * 24 * 3600 },
  { unit: "day", seconds: 24 * 3600 },
  { unit: "hour", seconds: 3600 },
  { unit: "minute", seconds: 60 },
];

/** Parses the values a timestamp may arrive as; `null` when it is absent or invalid. */
export function toDate(value: Date | string | number | null | undefined): Date | null {
  if (value === null || value === undefined || value === "") return null;
  const date = value instanceof Date ? value : new Date(value);
  if (Number.isNaN(date.getTime())) return null;
  return date;
}

/** Relative text for a moment ("2 hours ago", "yesterday", "now") with QuickJS fallback. */
export function formatRelativeTime(value: Date, locale: string, now: Date = new Date()): string {
  const RTF = (
    Intl as unknown as {
      RelativeTimeFormat?: new (
        loc: string,
        opts: { numeric: "auto" },
      ) => {
        format: (n: number, unit: RelUnit) => string;
      };
    }
  ).RelativeTimeFormat;
  if (typeof RTF === "function") {
    const formatter = new RTF(locale, { numeric: "auto" });
    const deltaSeconds = Math.round((value.getTime() - now.getTime()) / 1000);
    const magnitude = Math.abs(deltaSeconds);
    for (const step of steps) {
      if (magnitude >= step.seconds) {
        return formatter.format(Math.trunc(deltaSeconds / step.seconds), step.unit);
      }
    }
    return formatter.format(0, "second");
  }
  return new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }).format(value);
}
