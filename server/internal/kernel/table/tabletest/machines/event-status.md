# event-status

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/event-status.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/event` (the table is declared there with `table.New("event-status", ...)`) |
| Kind | persisted |
| State lives in | events.status |
| Only writer | `event/store.Events` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| Absent | no `events` row | yes | no (row can also be deleted by owner cascade) | migration:51 |
| active | the live Event; may hold members and covers; the only status listed/resolved/mutable | yes (on insert; column default) | no | migration:55 |
| redirected | superseded by another event that was active when the row was written; holds no members and no covers; one `event_redirects` row points old -> new, and it is never re-pointed: when its target later leaves active, the old id resolves to nothing (amendment 436) | no | no (nothing leaves it except row deletion; see Open O1) | migration:55-56, 2419-2429 |
| retired | no partition remains for it and no overlap with a new event; no members, no covers; no redirect row | no | no (a manual merge can still turn it into `redirected`, service.go:851) | server/internal/event/service.go:679 |

Initial: `Absent`, `active`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| publish-assign | owner projection publish assigns an event id to a segment (retained id, or fresh UUID) | server/internal/event/service.go:613-632 |
| publish-retire | same publish: every `active` event whose id was not assigned | service.go:679-686 |
| publish-redirect | same publish: unassigned event that overlaps a new segment (shared media > 0) | service.go:695-700, reconcile.go:127-152 |
| merge-survivor | POST /api/v1/events/merge, the `survivor_event_id` | service.go:762-870 |
| merge-source | POST /api/v1/events/merge, each other id in `event_ids` | service.go:851-858 |
| split-source | POST /api/v1/events/{id}/split, the event being split | service.go:873-957 |
| split-create | same split: the new event for the tail half | service.go:907-909 |
| patch-user-state | PATCH /api/v1/events/{id} (title / cover override / hidden) | commands.go:84-92 |
| add-members | POST /api/v1/events/{id}/members, target event | service.go:1002-1099 |
| remove-member | DELETE /api/v1/events/{id}/members/{mediaItemId} | service.go:960-999 |
| member-media-deleted | a media item is deleted; FK cascade removes its membership row | migration:566-568 |
| share | POST /api/v1/events/{id}/share | commands.go:280-306 |
| read | GET /api/v1/events/{id} and /api/v1/events/{id}/relations (the routes that resolve the id). GET /api/v1/events/{id}/assets resolves nothing and raises no event of this table: it lists the members held under the id (or its redirect's target) and owner, 200 with an empty list for any id that holds none (events.go:313-343, resolver.go:224-268; recordings events-read-errors, events-owner-scope; amendment 546) | resolver.go:134-218; events.go:292-295, :353-356; relations.go:44-49 |
| owner-deleted | user row deleted; FK cascade | migration:53 |
| restart | process restart. no code at startup touches `events.status`; `Service.InitializeBackfill` (app/app.go:852) only inserts `event_owner_state` for owners that have none | server/internal/event/service.go:92-143 |
| timeout (or cancel) | none exist for this state | n/a |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

Cell notation: `-> X` also covers "unchanged" for read-only events, with the statement that proves nothing else writes it. A `[Gn]` tag means the transition is conditional on guard Gn (Guards section); when the guard fails the outcome is the refusal named there.
Table 1: automatic publish events.

| State | publish-assign | publish-retire | publish-redirect | restart |
| --- | --- | --- | --- | --- |
| Absent | -> active — (service.go:613 `INSERT INTO events`, fresh UUID from reconcile.go:135 via `uuid.NewString` at service.go:250) | refused(no row: `UPDATE ... WHERE owner_id=? AND status='active'`, service.go:679-682) | refused(no row: `WHERE ... event_id IN (...)`, service.go:695-698) | -> Absent — resolved (undecided in the input): default: state persisted by committed transactions is kept as is; no recovery step. |
| active | -> active — (service.go:624-626 `ON CONFLICT(event_id) DO UPDATE SET status='active'`; retained identity) | -> retired — (service.go:679) | -> redirected — (service.go:695; inside the same transaction it first becomes `retired` at :679, then `redirected`; rows that point at this event are left as they are, service.go:707-716, amendment 436) [G9] | -> active — resolved (undecided in the input): default: state persisted by committed transactions is kept as is; no recovery step. |
| redirected | -> active — (service.go:624-626 upsert would reactivate; unreachable because loadPublished reads only active ids, service.go:374 `WHERE e.owner_id=? AND e.status='active'`; see O1) | refused(`AND status='active'` matches no row, service.go:681) | refused(not-applicable) — resolved (undecided in the input): default: refuse (idempotent no-op). | -> redirected — resolved (undecided in the input): default: state persisted by committed transactions is kept as is; no recovery step. |
| retired | -> active — (service.go:624-626; unreachable, same reason; see O1) | refused(`AND status='active'` matches no row, service.go:681) | -> redirected — (service.go:695, no status guard; reached when the event was just retired by publish-retire in the same transaction) | -> retired — resolved (undecided in the input): default: state persisted by committed transactions is kept as is; no recovery step. |

Table 2: manual correction events.

| State | merge-survivor | merge-source | split-source | split-create | patch-user-state |
| --- | --- | --- | --- | --- | --- |
| Absent | refused(ErrNotFound -> HTTP 404: `SELECT status` no rows, service.go:776-779) | refused(ErrNotFound -> 404, service.go:776-779) | refused(ErrConstraintConflict -> 409: no members so `splitAt<=0`, service.go:901-903) | -> active — (service.go:907 `INSERT INTO events ... 'active'`, fresh UUID service.go:905; only inserts when the source row is `status='active'`, service.go:909) | refused(ErrNotFound -> 404: resolver finds nothing, events.go:381-384; UpdateUserState affected!=1, commands.go:90-92) |
| active | -> active — (service.go:806 members inserted into survivor; status untouched. Order, amendment 436: the merge walks `event_ids` in order, and at each id an absent event refuses 404 first; the survivor's merge-survivor cell is taken once, at the first id that is not the survivor and before anything of that id is written, or after the walk when every id is the survivor; a merge after which the survivor holds no member is refused `event/operation-failed` -> HTTP 500 (BUG(port), B7) with nothing written: the old repairEventTx scanned a NULL min/max into int64, service.go:1101-1123, E105, reachable after member-media-deleted, E102) | -> redirected — (service.go:851 `UPDATE events SET status='redirected'`, preceded by member delete :799 and cover NULL :847, followed by redirect row :855; rows that point at this event are left as they are, service.go:854-858, amendment 436) | -> active — (source keeps status; members moved by `UPDATE event_media_items SET event_id=?` :915, range recomputed by repairEventTx :1129) [G7] | refused(PRIMARY KEY events.event_id, migration:52; id is a fresh UUID so not reachable) | refused(ErrNotFound -> 404: the Event holds no member of kind photo, video or live_photo, resolver.go:160-167, :198-204, events.go:381-384) ; refused(blank title -> 400, events.go:389-392) ; refused(cover not a UUID -> 400, events.go:402-404) ; -> active — (commands.go:84 `UPDATE events SET title_override=...`; the refusals after the resolution, in this order, the first decided from the row's members, a fact no state carries; the contradictory set and clear, 400, events.go:377-380, precedes the lookup and is in no cell, amendment 509; amendment 545) [G6] |
| redirected | refused(`event/absorbed` -> HTTP 500, BUG(port), B7, E103, amendment 436: an absorbed survivor is refused whether or not there are members to move. The old Merge never checked `status`, service.go:776-785, and failed in SQL either way: a member moved in trips `event_membership_active_insert`, migration:2359-2368, a source's redirect row trips 'redirect target must be active', migration:2393, and with no source repairEventTx scans a NULL min/max, service.go:1101-1123) | refused(PRIMARY KEY event_redirects.old_event_id, migration:611: second `INSERT INTO event_redirects` for the same old id, service.go:855; surfaces as unmapped error -> HTTP 500 via events.go:599-609) | refused(ErrConstraintConflict -> 409: no members, service.go:901-903) | refused(PRIMARY KEY events.event_id, migration:52) | refused(ErrNotFound -> 404: `WHERE ... status='active'` matches no row, commands.go:84-92; the API first resolves the id through the redirect, one hop as read does, and patches the TARGET event, events.go:381-411; the resolution refuses ErrNotFound -> 404 when the target is not active or holds no member of kind photo, video or live_photo, resolver.go:139-143, :160-167, :198-204; a target that resolves takes active x patch-user-state (amendment 545)) |
| retired | refused(ErrConstraintConflict -> HTTP 409, E103's default for a non-active survivor that is not absorbed, amendment 436: refused whether or not there are members to move. The old server answered 500 here for the reasons of a redirected survivor, migration:2359-2368, :2393, service.go:1101-1123, and no recording holds it) | -> redirected — (service.go:851; trigger `event_redirect_integrity_insert` requires source `redirected` and target `active`, migration:2381-2397; no row points at a retired event, which never held one, so none is re-pointed, amendment 436) | refused(ErrConstraintConflict -> 409, service.go:901-903) | refused(PRIMARY KEY events.event_id, migration:52) | refused(ErrNotFound -> 404: resolver `WHERE e.status = 'active'`, resolver.go:202, events.go:381-384) |

Table 3: membership, derived and lifecycle events.

| State | add-members | remove-member | member-media-deleted | share | read | owner-deleted |
| --- | --- | --- | --- | --- | --- | --- |
| Absent | refused(ErrNotFound -> 404, service.go:1013-1018) | refused(ErrWouldBeEmpty -> 409: count 0 <= 1, service.go:967-972) | refused(no membership rows exist) | refused(ErrNotFound -> 404, resolver.go:202 via commands.go:286) | refused(ErrNotFound -> 404, resolver.go:202,204) | refused(no row) |
| active | -> active — (service.go:1073 `INSERT INTO event_media_items`; target keeps status) [G4,G5] | -> active — (service.go:974 `DELETE FROM event_media_items`) [G3,G8] | -> active — (migration:566-568 cascade; event stays `active` with fewer or zero members; zero-member active events are refused 404 by every resolving route (read, share, patch-user-state), resolver.go:204, amendment 545, and are only removed by the next publish-retire) | refused(ErrNotFound -> 404: the Event holds no member of kind photo, video or live_photo, resolver.go:160-167, :198-204 via commands.go:286) ; -> active — (read-only: no write to `events`; shares the snapshot via `event:<id>` source ref, commands.go:280-306; the refusal first, decided from the row's members (amendment 545)) | refused(ErrNotFound -> 404: the Event holds no member of kind photo, video or live_photo, resolver.go:160-167, :198-204) ; refused(repository_id not a UUID -> 400: GET /events/{id} only, events.go:296-299, :617-628) ; refused(ErrNotFound -> 404: GET /events/{id} with a repository_id in which the Event holds no member of kind photo, video or live_photo, events.go:300-305, resolver.go:121-123) ; -> active — (read-only, resolver.go:134-218; GET /events/{id}, events.go:292-295, and /relations, events.go:353-356, relations.go:44-49, resolve; the refusals in this order after the resolution, the first decided from the row's members, a fact no state carries, amendments 508, 525, 526, 534; such an Event is left by member-media-deleted, questions.md E102; recording events-projection-read; amendment 545) | -> Absent — (migration:53 `ON DELETE CASCADE`) |
| redirected | refused(ErrNotFound -> 404: `targetStatus != "active"`, service.go:1019-1021) | refused(ErrWouldBeEmpty -> 409: a redirected event has 0 members, service.go:967-972) | refused(redirected events hold no member rows, migration:2419-2429) | refused(ErrNotFound -> 404: the redirect's target is not active or holds no member of kind photo, video or live_photo, resolver.go:139-143, :160-167, :198-204 via commands.go:286) ; -> redirected — (read-only; `ResolveTx` follows `event_redirects` one hop as read does and snapshots the TARGET event, resolver.go:139-143, commands.go:286; amendment 545) | refused(ErrNotFound -> 404: the redirect's target is not active or holds no member of kind photo, video or live_photo, resolver.go:139-143, :160-167, :198-204) ; refused(repository_id not a UUID -> 400: GET /events/{id} only, events.go:296-299) ; refused(ErrNotFound -> 404: GET /events/{id} with a repository_id in which the target holds no member of kind photo, video or live_photo, events.go:300-305, resolver.go:121-123) ; -> redirected — (read-only; response carries `redirected_from`, resolver.go:140. Resolution follows exactly one hop and then requires the target `active` with a member, else ErrNotFound -> 404, resolver.go:139-143, :202-204: after merge [5,6] into 5 and [4,5] into 4 the row 6 -> 5 stays and GET of 6 answers 404, recording events-merge-redirect "first absorbed id after second merge", amendment 436; amendment 545) | -> Absent — (migration:53; also cascades the redirect row, migration:618-621) |
| retired | refused(ErrNotFound -> 404, service.go:1019-1021) | refused(ErrWouldBeEmpty -> 409, service.go:967-972) | refused(retired events hold no member rows, migration:2419-2429) | refused(ErrNotFound -> 404, resolver.go:202) | refused(ErrNotFound -> 404, resolver.go:202) | -> Absent — (migration:53) |

Added columns: events the input declares without a matrix column.

| State | timeout (or cancel) |
| --- | --- |
| Absent | -> Absent — added column: none exists for this machine |
| active | -> active — added column: none exists for this machine |
| redirected | -> redirected — added column: none exists for this machine |
| retired | -> retired — added column: none exists for this machine |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| Absent | restart | `-> Absent` | default: state persisted by committed transactions is kept as is; no recovery step. [input Open; questions.md F] |
| active | restart | `-> active` | default: state persisted by committed transactions is kept as is; no recovery step. [input Open; questions.md F] |
| redirected | publish-redirect | `refused(not-applicable)` | default: refuse (idempotent no-op). [input Open; questions.md F] |
| redirected | restart | `-> redirected` | default: state persisted by committed transactions is kept as is; no recovery step. [input Open; questions.md F] |
| retired | restart | `-> retired` | default: state persisted by committed transactions is kept as is; no recovery step. [input Open; questions.md F] |
| Absent | timeout | `-> Absent` | column added (the input declares the event and has no column for it): none exists for this machine |
| active | timeout | `-> active` | column added (the input declares the event and has no column for it): none exists for this machine |
| redirected | timeout | `-> redirected` | column added (the input declares the event and has no column for it): none exists for this machine |
| retired | timeout | `-> retired` | column added (the input declares the event and has no column for it): none exists for this machine |
