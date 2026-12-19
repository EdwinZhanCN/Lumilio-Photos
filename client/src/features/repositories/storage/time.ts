/** Time formatting for the storage surface, so every timestamp reads the same way. */
export function formatClockTime(
  value: string | null | undefined,
  locale: string,
  fallback = "—",
): string {
  if (!value) return fallback;
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) return fallback;
  // Intl.DateTimeFormat, not toLocale*String: the engines agree on it (contract 5).
  return new Intl.DateTimeFormat(locale, { hour: "2-digit", minute: "2-digit" }).format(parsed);
}

export function formatDateTime(
  value: string | null | undefined,
  locale: string,
  fallback = "—",
): string {
  if (!value) return fallback;
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) return fallback;
  return new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }).format(parsed);
}
