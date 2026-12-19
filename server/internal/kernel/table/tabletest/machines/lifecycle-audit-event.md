# lifecycle-audit-event

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/lifecycle-audit-event.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/storage` (the table is declared there with `table.New("lifecycle-audit-event", ...)`) |
| Kind | persisted |
| State lives in | lifecycle_audit_events |
| Only writer | `storage/store.Audit` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | no row | yes (pseudo) | no | - |
| succeeded | the action finished normally (default when empty) | no | yes | A:15-20, :159-162, M:733 |
| failed | the action failed; `failure_stage` says where | no | yes | A:17, M:733 |
| rejected | the action was refused before it started | no | yes | A:18, M:733 |
| recovered | startup/maintenance recovery completed an interrupted operation (journal completion by recovery, and trash/restore recovery) | no | yes | A:19, server/internal/storage/lifecycle_operation.go:359, :408, server/internal/storage/trash/recover.go:197, :275 |

Initial: `(none)`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| U1 insert_succeeded | `RecordLifecycleAudit` / `RecordLifecycleAuditTx` with result `succeeded` or empty | A:70-107, :159-162 |
| U2 insert_failed | same, result `failed` | A:70-107 |
| U3 insert_rejected | same, result `rejected` | A:70-107 |
| U4 insert_recovered | same, result `recovered` (recovery paths) | A:70-107 |
| U5 insert_invalid | same, with a value outside the CHECK sets or an out-of-length `actor`/`action`, or non-JSON details | M:719-737 |
| U6 user_deleted | the referenced `users` row is deleted: `actor_user_id` is set NULL; the rest of the row is kept | M:723 |
| U7 modify_attempt | any UPDATE/DELETE of an audit row: no code issues one | queries/lifecycle_audit_events.sql:1-20 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | U1 insert_succeeded | U2 insert_failed | U3 insert_rejected | U4 insert_recovered | U5 insert_invalid | U6 user_deleted | U7 modify_attempt |
| --- | --- | --- | --- | --- | --- | --- | --- |
| (none) | -> succeeded — A:94-105 | -> failed — A:94-105 | -> rejected — A:94-105 | -> recovered — A:94-105 | refused(CHECK constraint error "persist lifecycle audit event"; no row) — A:103-105, M:719-737 | refused(no row) | refused(no row) |
| succeeded | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> succeeded — (`actor_user_id` NULL) M:723 | refused(no code path) |
| failed | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> failed — (`actor_user_id` NULL) M:723 | refused(no code path) |
| rejected | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> rejected — (`actor_user_id` NULL) M:723 | refused(no code path) |
| recovered | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> recovered — (`actor_user_id` NULL) M:723 | refused(no code path) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| succeeded | U1 insert_succeeded | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| succeeded | U2 insert_failed | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| succeeded | U3 insert_rejected | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| succeeded | U4 insert_recovered | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| succeeded | U5 insert_invalid | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| failed | U1 insert_succeeded | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| failed | U2 insert_failed | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| failed | U3 insert_rejected | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| failed | U4 insert_recovered | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| failed | U5 insert_invalid | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| rejected | U1 insert_succeeded | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| rejected | U2 insert_failed | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| rejected | U3 insert_rejected | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| rejected | U4 insert_recovered | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| rejected | U5 insert_invalid | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| recovered | U1 insert_succeeded | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| recovered | U2 insert_failed | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| recovered | U3 insert_rejected | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| recovered | U4 insert_recovered | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| recovered | U5 insert_invalid | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
