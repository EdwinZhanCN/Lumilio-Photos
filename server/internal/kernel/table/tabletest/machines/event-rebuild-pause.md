# event-rebuild-pause

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/event-rebuild-pause.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/event` (the table is declared there with `table.New("event-rebuild-pause", ...)`) |
| Kind | persisted |
| State lives in | event_owner_state.automatic_rebuild_paused |
| Only writer | `event/store.OwnerState` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| Uninitialized | no `event_owner_state` row | yes | no | n/a |
| Enabled | row exists, `automatic_rebuild_paused=0` | no | no | migration:577 (DEFAULT 0) |
| Paused | row exists, `automatic_rebuild_paused=1` | no | no | server/internal/event/commands.go:237-241 |

Initial: `Uninitialized`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| pause | PATCH /api/v1/events/rebuild/state `paused:true` | server/internal/api/events/events.go:250, server/internal/event/commands.go:230 |
| unpause | PATCH ... `paused:false` | same |
| init-by-request | POST /api/v1/events/rebuild inserts the row (flag 0, source_revision 1) | server/internal/event/commands.go:119-121 |
| init-by-publish | publish inserts the row with `ON CONFLICT DO NOTHING` (flag 0) | server/internal/event/service.go:562-565 |
| publish-attempt | projection commit or any publish reads the flag | server/internal/event/service.go:567-575 |
| fact-changed | `MarkEventFactsChanged` upserts the owner's row (flag default 0; on conflict only the revisions move): `pipeline/compose.ApplyMetadata`, the trash commits, and the follower `event_owner_state_follow_asset_delete` (amendments 231, 257, 332) | server/internal/event/service.go:44-55 |
| restart (or timeout, cancel) | startup `InitializeBackfill` inserts the row (flag 0) for every user that has none; no code touches the flag of an existing row; no expiry (amendment 332) | server/app/app.go:852; server/internal/event/service.go:72-118 (grep of `automatic_rebuild_paused` shows only commands.go, service.go, migration) |

## Event aliases

A declared event, or an input column, that a column of the table decides under another name (DESIGN 5.1).

| Event | Decided by column |
| --- | --- |
| restart / timeout / cancel | restart |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | pause | unpause | init-by-request | init-by-publish | publish-attempt | restart |
| --- | --- | --- | --- | --- | --- | --- |
| Uninitialized | -> Paused — (INSERT row with flag=?, commands.go:236-241) | -> Enabled — (INSERT row flag 0; source 0 so no run queued, commands.go:236-241, 247) | -> Enabled — (commands.go:119-121) | -> Enabled — (service.go:562-565) | -> Enabled — (row created first, then publish proceeds, service.go:562-565) | -> Enabled — (`InitializeBackfill` inserts the row for every user without one, flag default 0: server/app/app.go:852; event/service.go:72-118; amendment 332, was `-> Uninitialized`) |
| Enabled | -> Paused — (ON CONFLICT UPDATE, commands.go:239-241) | -> Enabled — (idempotent UPDATE; if source>published and no queued/running run, inserts queued run and requests projection, commands.go:247-262) [G1] | -> Enabled — (DO NOTHING, commands.go:121) | -> Enabled — (DO NOTHING, service.go:564) | -> Enabled — (publish proceeds, service.go:574) | -> Enabled — resolved (undecided in the input): default: keep the flag as stored. |
| Paused | -> Paused — (idempotent UPDATE) | -> Enabled — (commands.go:239, plus G1 run insert) | -> Paused — (DO NOTHING; request still inserts a queued run and calls RequestEventProjectionTx, flag untouched, commands.go:121-144) | -> Paused — (DO NOTHING) | refused(ErrPaused, service.go:574-575; HTTP 409 via events.go:603-605) | -> Paused — resolved (undecided in the input): default: keep the flag as stored. |

| State | fact-changed |
| --- | --- |
| Uninitialized | -> Enabled — (INSERT, flag default 0, service.go:47-52; amendment 332) |
| Enabled | -> Enabled — (ON CONFLICT moves `source_revision` and `revision` only, service.go:52-55) |
| Paused | -> Paused — (same; the flag is untouched, service.go:52-55) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| Enabled | restart | `-> Enabled` | default: keep the flag as stored. [input Open; questions.md F] |
| Paused | restart | `-> Paused` | default: keep the flag as stored. [input Open; questions.md F] |
