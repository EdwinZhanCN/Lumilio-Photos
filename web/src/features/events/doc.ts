/**
 * # Events
 *
 * Events owns deterministic, user-correctable photo and video organization.
 * Audio belongs in Music and cannot be added to an Event.
 *
 * ## State
 *
 * Server Event state remains in TanStack Query through {@link useEvents} and
 * {@link useEvent}. {@link useEventRebuildStatus} polls the owner-wide rebuild
 * lifecycle only while a source revision is pending. Gallery selection remains
 * owned by the Assets scope. List and detail apply Repository Browse Scope as
 * a read projection; counts, cover, and gallery come from that same resolved
 * photo/video set, also used for viewer navigation and Event share snapshots.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart TD
 *     ROUTES["Event routes"] --> FLOWS["Index and detail flows"]
 *     FLOWS --> SHEET["ContactSheet"]
 *     FLOWS --> STRIP["RouteStrip"]
 *     FLOWS --> BROWSER["Assets public entry"]
 *     FLOWS --> API["Event query hooks"]
 * ```
 *
 * {@link EventsIndexFlow} is a Table page: one contact sheet per Event in a
 * cover tile, titled by its date range (a name a person gave it takes the
 * title and the dates move to the caption), with the count at the right end.
 * The word "Event" is never a title. {@link ContactSheet} lays frames out as
 * one large and three small and comes up once, frame after frame; with the
 * one cover the Server returns today it is that single frame, drawn by
 * {@link eventFrames}, which is where more frames will arrive.
 *
 * {@link EventDetailFlow} is a typographic header over the public Assets
 * browser constrained by `event_id`. Above the grid sits {@link RouteStrip}:
 * the route of the Event's located assets, in capture order from
 * {@link useEventRoute}, drawn once on a plain strip and absent unless two
 * distinct places exist. Editing, merging, adding assets and sharing are
 * dialogs ({@link EventEditModal}, {@link EventMergeDialog},
 * {@link EventAddMediaModal}); {@link EventPicker} is the searchable list the
 * merge and move dialogs share. {@link useEventBulkActions} owns
 * selection-derived cover, split, move, remove, and snapshot-share workflows.
 *
 * ## Data
 *
 * {@link EventSummary} is generated from OpenAPI and carries canonical and
 * projected counts from the shared Event resolver. An Event's title is its
 * date range in its own time zone ({@link eventDateRange}), or the name a
 * person gave it; it is never persisted prose. The Server has no place names,
 * no several frames per Event, and no route endpoint yet; each gap is an
 * adapter in this feature and a line in the backend backlog.
 *
 * @module
 */
import type { useEvent, useEventRebuildStatus, useEvents } from "./api/useEvents.ts";
import type { EventDetailFlow } from "./flows/detail/EventDetailFlow.tsx";
import type EventEditModal from "./flows/detail/components/EventEditModal.tsx";
import type EventMergeDialog from "./flows/detail/components/EventMergeDialog.tsx";
import type EventAddMediaModal from "./flows/detail/components/EventAddMediaModal.tsx";
import type { RouteStrip } from "./flows/detail/components/RouteStrip.tsx";
import type { ContactSheet } from "./flows/index/ContactSheet.tsx";
import type { useEventRoute } from "./api/useEventRoute.ts";
import type { eventFrames } from "./model/frames.ts";
import type EventPicker from "./flows/detail/components/EventPicker.tsx";
import type { useEventBulkActions } from "./flows/detail/useEventBulkActions.tsx";
import type { EventsIndexFlow } from "./flows/index/EventsIndexFlow.tsx";
import type { EventSummary, eventDateRange } from "./model/event.ts";

export {};
