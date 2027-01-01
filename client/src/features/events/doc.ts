/**
 * # Events
 *
 * Events owns the Server's events: the list, an event's page with its route
 * strip and wall, and splitting, merging and editing them.
 *
 * ## State
 *
 * Pages keep their event in local signals; an event's assets are the Assets
 * wall with `eventId`.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   EventsPage --> EventPage
 *   EventPage --> RouteStrip
 *   EventPage --> dialogs["Split, merge, edit"]
 * ```
 *
 * ## Data
 *
 * {@link listEvents}, {@link getEvent}, {@link patchEvent}, {@link splitEvent},
 * {@link mergeEvents}, {@link addToEvent}, {@link removeFromEvent} and
 * {@link rebuildEvents}; {@link eventTitle} names an event. The Server chooses
 * the frames of its contact sheet, names its places and draws up its route.
 *
 * @module
 */
import type { EventPage } from "./EventPage";
import type { EventsPage } from "./EventsPage";
import type { RouteStrip } from "./RouteStrip";
import type { addToEvent, getEvent, listEvents, mergeEvents, patchEvent, rebuildEvents, removeFromEvent, splitEvent } from "./api";
import type { eventTitle } from "./model";

export {};
