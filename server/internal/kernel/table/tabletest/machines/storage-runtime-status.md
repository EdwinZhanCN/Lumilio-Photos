# storage-runtime-status

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/storage-runtime-status.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/storage` (the table is declared there with `table.New("storage-runtime-status", ...)`) |
| Kind | derived |
| State lives in | storage.RuntimeStatus(facts) |
| Only writer | `none (pure function)` |
| Serialized by | nothing: a pure function of facts read in one snapshot |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| degraded | Default Storage Location row or primary repository record absent (reason `storage_recovery_required`) | yes (fresh catalog) | no | server/internal/storage/runtime_status.go:29-32,44-49 |
| active | Both anchors exist | no | no | server/internal/storage/runtime_status.go:41 |

Initial: `degraded`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| default-location-registered | Startup registers the default Storage Location | server/app/app.go:483 |
| primary-created | Setup create or adopt inserts the primary row | server/internal/storage/repo_manager.go:407-419 |
| primary-row-lost | Row deleted (no code path; policy withholds detach) | server/internal/storage/repository_actions.go:156-158 |
| default-location-row-lost | No code path observed | UNKNOWN |
| query-error | Reader error other than no-rows returns an error, not a state | server/internal/storage/runtime_status.go:30-32,36-38 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | default-location-registered | primary-created | primary-row-lost | default-location-row-lost | query-error |
| --- | --- | --- | --- | --- | --- |
| degraded | -> degraded — (still needs a primary) server/internal/storage/runtime_status.go:34-40 | -> active — (if the location exists) server/internal/storage/runtime_status.go:41 | -> degraded — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse. | -> degraded — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse. | refused(error returned, no status) — server/internal/storage/runtime_status.go:30-32 |
| active | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> degraded — server/internal/storage/runtime_status.go:34-40 | -> degraded — server/internal/storage/runtime_status.go:29-32 | refused(error returned, no status) — server/internal/storage/runtime_status.go:30-38 |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| degraded | primary-row-lost | `-> degraded` | environment event with no caller to refuse: no effect. Default: refuse. [input Open; questions.md F] |
| degraded | default-location-row-lost | `-> degraded` | environment event with no caller to refuse: no effect. Default: refuse. [input Open; questions.md F] |
| active | default-location-registered | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| active | primary-created | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
