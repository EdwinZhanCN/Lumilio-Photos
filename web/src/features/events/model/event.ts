import type { components } from "@/lib/http-commons";

export type EventSummary = components["schemas"]["EventSummaryDTO"];
export type EventDetail = components["schemas"]["EventDetailDTO"];
export type EventPatch = components["schemas"]["EventPatchRequestDTO"];
export type EventShareRequest = components["schemas"]["EventShareRequestDTO"];

/** The name a person gave the Event, or undefined while the system's own title applies. */
export function eventName(event: Pick<EventSummary, "title_override">): string | undefined {
  const override = event.title_override?.trim();
  return override ? override : undefined;
}

const dateOptions = { day: "numeric", month: "long", year: "numeric" } as const;

function dateFormatter(locale: string | undefined, timeZone: string | undefined) {
  try {
    return new Intl.DateTimeFormat(locale, { ...dateOptions, timeZone });
  } catch {
    // An unknown time zone name: show the dates in the viewer's own zone.
    return new Intl.DateTimeFormat(locale, dateOptions);
  }
}

/**
 * The Event's dates as the system's title: "12–14 June 2025", or one date for
 * a single day. Days are read in the Event's own time zone so a late evening
 * does not slip onto the next date. Empty when the Event has no start.
 */
export function eventDateRange(
  event: Partial<Pick<EventSummary, "start_at" | "end_at" | "timezone">>,
  locale?: string,
): string {
  if (event.start_at === undefined) return "";
  const start = new Date(event.start_at / 1000);
  const end = new Date((event.end_at ?? event.start_at) / 1000);
  const formatter = dateFormatter(locale, event.timezone || undefined);
  const first = formatter.format(start);
  if (first === formatter.format(end)) return first;
  return formatter.formatRange(start, end);
}

/**
 * An Event's title: the name a person gave it, otherwise its date range.
 * Never a generic word. `undated` is only for an Event with no start at all.
 */
export function eventTitle(
  event: Partial<Pick<EventSummary, "title_override" | "start_at" | "end_at" | "timezone">>,
  locale: string | undefined,
  undated: string,
): string {
  return eventName(event) ?? (eventDateRange(event, locale) || undated);
}
