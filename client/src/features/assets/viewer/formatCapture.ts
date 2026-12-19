/** A capture time written as a date and a time, in the zone it was captured in when that is known. */
export function formatCaptureStamp(
  iso: string | undefined | null,
  offsetMinutes: number | null | undefined,
  locale: string | undefined,
  timeStyle: "short" | "medium",
): string {
  if (!iso) return "";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  const options: Intl.DateTimeFormatOptions = { dateStyle: "long", timeStyle };
  if (typeof offsetMinutes === "number") {
    const abs = Math.abs(offsetMinutes);
    const hh = String(Math.floor(abs / 60)).padStart(2, "0");
    const mm = String(abs % 60).padStart(2, "0");
    options.timeZone = `${offsetMinutes < 0 ? "-" : "+"}${hh}:${mm}`;
  }
  try {
    return new Intl.DateTimeFormat(locale, options).format(date);
  } catch {
    return date.toLocaleString(locale);
  }
}
