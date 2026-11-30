# Events

Events owns deterministic, user-correctable photo and video organization.
Audio belongs in Music and cannot be added to an Event.

## State

Server Event state remains in TanStack Query through [useEvents](./api/useEvents.ts) and
[useEvent](./api/useEvents.ts). [useEventRebuildStatus](./api/useEvents.ts) polls the owner-wide rebuild
lifecycle only while a source revision is pending. Gallery selection remains
owned by the Assets scope. List and detail apply Repository Browse Scope as
a read projection; counts, cover, and gallery come from that same resolved
photo/video set, also used for viewer navigation and Event share snapshots.

## Flows

```mermaid
flowchart TD
    ROUTES["Event routes"] --> FLOWS["Index and detail flows"]
    FLOWS --> SHEET["ContactSheet"]
    FLOWS --> STRIP["RouteStrip"]
    FLOWS --> BROWSER["Assets public entry"]
    FLOWS --> API["Event query hooks"]
```

[EventsIndexFlow](./flows/index/EventsIndexFlow.tsx) is a Table page: one contact sheet per Event in a
cover tile, titled by its date range (a name a person gave it takes the
title and the dates move to the caption), with the count at the right end.
The word "Event" is never a title. [ContactSheet](./flows/index/ContactSheet.tsx) lays frames out as
one large and three small and comes up once, frame after frame; with the
one cover the Server returns today it is that single frame, drawn by
[eventFrames](./model/frames.ts), which is where more frames will arrive.

[EventDetailFlow](./flows/detail/EventDetailFlow.tsx) is a typographic header over the public Assets
browser constrained by `event_id`. Above the grid sits [RouteStrip](./flows/detail/components/RouteStrip.tsx):
the route of the Event's located assets, in capture order from
[useEventRoute](./api/useEventRoute.ts), drawn once on a plain strip and absent unless two
distinct places exist. Editing, merging, adding assets and sharing are
dialogs ([EventEditModal](./flows/detail/components/EventEditModal.tsx), [EventMergeDialog](./flows/detail/components/EventMergeDialog.tsx),
[EventAddMediaModal](./flows/detail/components/EventAddMediaModal.tsx)); [EventPicker](./flows/detail/components/EventPicker.tsx) is the searchable list the
merge and move dialogs share. [useEventBulkActions](./flows/detail/useEventBulkActions.tsx) owns
selection-derived cover, split, move, remove, and snapshot-share workflows.

## Data

[EventSummary](./model/event.ts) is generated from OpenAPI and carries canonical and
projected counts from the shared Event resolver. An Event's title is its
date range in its own time zone ([eventDateRange](./model/event.ts)), or the name a
person gave it; it is never persisted prose. The Server has no place names,
no several frames per Event, and no route endpoint yet; each gap is an
adapter in this feature and a line in the backend backlog.
