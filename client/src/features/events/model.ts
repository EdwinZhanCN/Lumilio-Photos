// Copied from web/src/features/events/model/event.ts (contract 1). One change:
// formatRange is used only where the engine has it (QuickJS may not), else
// the two dates joined with an en dash.
import type { components } from "lumilio-api";

export type EventSummary = components["schemas"]["EventSummaryDTO"];
export type EventDetail = components["schemas"]["EventDetailDTO"];
export type EventPatch = components["schemas"]["EventPatchRequestDTO"];

/** The name a person gave the Event, or undefined while the system's own title applies. */
export function eventName(event: Pick<EventSummary, "title_override">): string | undefined {
  const override = event.title_override?.trim();
  return override ? override : undefined;
}

/** Where the Event was photographed, as its line of facts: "Kyoto, Nara"; empty while no place has a name. */
export function eventPlaces(event: Partial<Pick<EventSummary, "place_names">>): string {
  return (event.place_names ?? []).join(", ");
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
 * a single day, read in the Event's own time zone. Empty when it has no start.
 */
export function eventDateRange(event: Partial<Pick<EventSummary, "start_at" | "end_at" | "timezone">>, locale?: string): string {
  if (event.start_at === undefined) return "";
  const start = new Date(event.start_at / 1000);
  const end = new Date((event.end_at ?? event.start_at) / 1000);
  const formatter = dateFormatter(locale, event.timezone || undefined);
  const first = formatter.format(start);
  const last = formatter.format(end);
  if (first === last) return first;
  const ranged = formatter as Intl.DateTimeFormat & { formatRange?: (a: Date, b: Date) => string };
  return typeof ranged.formatRange === "function" ? ranged.formatRange(start, end) : `${first} – ${last}`;
}

/** An Event's title: the name a person gave it, otherwise its date range; `undated` only without a start. */
export function eventTitle(event: Partial<Pick<EventSummary, "title_override" | "start_at" | "end_at" | "timezone">>, locale: string | undefined, undated: string): string {
  return eventName(event) ?? (eventDateRange(event, locale) || undated);
}
