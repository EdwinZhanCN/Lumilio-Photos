# event-rebuild-run

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/event-rebuild-run.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/event` (the table is declared there with `table.New("event-rebuild-run", ...)`) |
| Kind | persisted |
| State lives in | event_rebuild_runs |
| Only writer | `event/store.RebuildRuns` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| Absent | no run row | yes | no | n/a |
| queued | an owner-wide rebuild was requested; waiting for a publish at or beyond `requested_revision` | yes (only value ever inserted) | no | commands.go:139-140, 254 |
| running | CHECK value; NO code writes it (scheduler/worker never marks a run started; `started_at` is never written) | no | no | migration:599; UNKNOWN: nothing sets it |
| succeeded | a publish reached `requested_revision`; carries `published_revision`, `finished_at`, `event_count`, `member_count` | no | yes | server/internal/event/service.go:739-745 |
| failed | CHECK value; NO code writes it; `error_code` is never written (status DTO reads it: commands.go:191-217) | no | yes (by name) | migration:599; UNKNOWN: nothing sets it |
| stale | CHECK value; NO code writes it | no | yes (by name) | migration:599; UNKNOWN: nothing sets it |

Initial: `Absent`, `queued`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| request-rebuild | POST /api/v1/events/rebuild (owner, or admin naming `owner_id`) | server/internal/api/events/events.go:218-237, commands.go:116-151 |
| resume-unpaused | PATCH /api/v1/events/rebuild/state with `paused:false` while `source_revision > published_revision` | commands.go:228-266 |
| publish-success | any successful owner publish (automatic after a fact change, or after a request) at source revision R: completes every run of the owner with `requested_revision <= R` | event/service.go:739-745 |
| publish-rejected | publish aborted: `ErrPaused`, `ErrStaleRevision`, any SQL error, or constraint conflict from segmentation/reconcile; transaction is rolled back, no run row touched | event/service.go:574-581,727-737; app/pipeline_runtime.go:501-512 |
| restart | process restart | none: no startup code reads `event_rebuild_runs` (grep of server/ shows only commands.go and service.go) |
| timeout (or cancel) | none exist | n/a |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | request-rebuild | resume-unpaused | publish-success | publish-rejected | restart |
| --- | --- | --- | --- | --- | --- |
| Absent | -> queued — (commands.go:139 `INSERT INTO event_rebuild_runs ... 'queued'`) | -> queued — (commands.go:254) [G2] | refused(no row: `UPDATE event_rebuild_runs ... WHERE owner_id=? AND state IN ('queued','running') AND requested_revision<=?` matches nothing, service.go:739-742) | refused(no row) | -> Absent — resolved (undecided in the input): a `queued` run is kept across restart; the deriver re-derives work from revisions |
| queued | -> queued — (no new row: existing id reused, `SELECT run_id ... state IN ('queued','running')`, commands.go:128-135; response returns the existing `run_id`) | -> queued — (no new row, `queued != 0` skips the insert, commands.go:252-253) | -> succeeded — (service.go:739) [G1] | -> queued — (publish transaction rolled back, nothing written; run stays queued indefinitely) | -> queued — resolved (undecided in the input): a `queued` run is kept across restart; the deriver re-derives work from revisions |
| running | -> running — (existing row reused by the same lookup, commands.go:130-134; unreachable, nothing writes `running`) | -> running — (commands.go:252; unreachable) | -> succeeded — (service.go:739 `state IN ('queued','running')`; unreachable) | -> running — resolved (undecided in the input): default: leave row unchanged. | -> queued — resolved (undecided in the input): a run left `running` by a dead process returns to `queued` at startup and is re-derived (questions.md A7, A8) |
| succeeded | -> succeeded — (this row untouched; a NEW queued row is inserted, commands.go:139) | -> succeeded — (this row untouched; new queued row only if none queued/running, commands.go:252-254) | refused(`state IN ('queued','running')` excludes it, service.go:741) | refused(no write) | -> succeeded — resolved (undecided in the input): a `queued` run is kept across restart; the deriver re-derives work from revisions |
| failed | -> failed — (row untouched; new queued row inserted, commands.go:139; unreachable state) | -> failed — (row untouched; unreachable) | refused(`state IN ('queued','running')`, service.go:741) | -> failed — resolved (undecided in the input): default: leave row unchanged. | -> failed — resolved (undecided in the input): a `queued` run is kept across restart; the deriver re-derives work from revisions |
| stale | -> stale — (row untouched; new queued row inserted; unreachable state) | -> stale — (unreachable) | refused(`state IN ('queued','running')`, service.go:741) | -> stale — resolved (undecided in the input): default: leave row unchanged. | -> stale — resolved (undecided in the input): a `queued` run is kept across restart; the deriver re-derives work from revisions |

Added columns: events the input declares without a matrix column.

| State | timeout (or cancel) |
| --- | --- |
| Absent | -> Absent — added column: none exists; none is added (questions.md A8) |
| queued | -> queued — added column: none exists; none is added (questions.md A8) |
| running | -> running — added column: none exists; none is added (questions.md A8) |
| succeeded | -> succeeded — added column: none exists; none is added (questions.md A8) |
| failed | -> failed — added column: none exists; none is added (questions.md A8) |
| stale | -> stale — added column: none exists; none is added (questions.md A8) |

## Unreachable states

No cell of this table leads to these states from an initial state. They stay declared because the HTTP contract or the catalog can hold the value (questions.md A7); every event in them is decided above.

- `running`
- `failed`
- `stale`

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| Absent | restart | `-> Absent` | a `queued` run is kept across restart; the deriver re-derives work from revisions [input Open; questions.md F] |
| queued | restart | `-> queued` | a `queued` run is kept across restart; the deriver re-derives work from revisions [input Open; questions.md F] |
| running | publish-rejected | `-> running` | default: leave row unchanged. [input Open; questions.md F] |
| running | restart | `-> queued` | a run left `running` by a dead process returns to `queued` at startup and is re-derived (questions.md A7, A8) [input Open; questions.md F] |
| succeeded | restart | `-> succeeded` | a `queued` run is kept across restart; the deriver re-derives work from revisions [input Open; questions.md F] |
| failed | publish-rejected | `-> failed` | default: leave row unchanged. [input Open; questions.md F] |
| failed | restart | `-> failed` | a `queued` run is kept across restart; the deriver re-derives work from revisions [input Open; questions.md F] |
| stale | publish-rejected | `-> stale` | default: leave row unchanged. [input Open; questions.md F] |
| stale | restart | `-> stale` | a `queued` run is kept across restart; the deriver re-derives work from revisions [input Open; questions.md F] |
| Absent | timeout | `-> Absent` | column added (the input declares the event and has no column for it): none exists; none is added (questions.md A8) |
| queued | timeout | `-> queued` | column added (the input declares the event and has no column for it): none exists; none is added (questions.md A8) |
| running | timeout | `-> running` | column added (the input declares the event and has no column for it): none exists; none is added (questions.md A8) |
| succeeded | timeout | `-> succeeded` | column added (the input declares the event and has no column for it): none exists; none is added (questions.md A8) |
| failed | timeout | `-> failed` | column added (the input declares the event and has no column for it): none exists; none is added (questions.md A8) |
| stale | timeout | `-> stale` | column added (the input declares the event and has no column for it): none exists; none is added (questions.md A8) |
