const steps: Array<{ unit: Intl.RelativeTimeFormatUnit; seconds: number }> = [
  { unit: "year", seconds: 365 * 24 * 3600 },
  { unit: "month", seconds: 30 * 24 * 3600 },
  { unit: "day", seconds: 24 * 3600 },
  { unit: "hour", seconds: 3600 },
  { unit: "minute", seconds: 60 },
];

/**
 * Relative text for a moment ("2 hours ago", "yesterday", "now"). Rounds to the
 * largest whole unit; anything under a minute is "now".
 */
export function formatRelativeTime(value: Date, locale: string, now: Date = new Date()): string {
  const formatter = new Intl.RelativeTimeFormat(locale, { numeric: "auto" });
  const deltaSeconds = Math.round((value.getTime() - now.getTime()) / 1000);
  const magnitude = Math.abs(deltaSeconds);
  for (const step of steps) {
    if (magnitude >= step.seconds) {
      return formatter.format(Math.trunc(deltaSeconds / step.seconds), step.unit);
    }
  }
  return formatter.format(0, "second");
}

/** Parses the values a timestamp may arrive as; `null` when it is absent or invalid. */
export function toDate(value: Date | string | number | null | undefined): Date | null {
  if (value === null || value === undefined || value === "") return null;
  const date = value instanceof Date ? value : new Date(value);
  return Number.isNaN(date.getTime()) ? null : date;
}
