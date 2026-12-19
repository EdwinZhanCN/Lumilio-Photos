# repository-lifecycle-lease

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/repository-lifecycle-lease.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/repofs` (the table is declared there with `table.New("repository-lifecycle-lease", ...)`) |
| Kind | memory |
| State lives in | access.Lease per repository, per location, and per target path of a create or adopt (exclusive only; amendment 096) |
| Only writer | `access.Coordinator` |
| Serialized by | one `cell.Cell` (leaf critical section, no wait inside; DESIGN 6.4) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| free | no holder, no waiter | yes | no | server/internal/storage/access/coordinator.go:395-400 |
| shared-held | `shared > 0`, no exclusive (Storage Location child operations) | no | no | server/internal/storage/access/coordinator.go:402-408 |
| exclusive-held | `exclusive == true` | no | no | server/internal/storage/access/coordinator.go:402-408 |

Initial: `free`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| acquire-exclusive-repository | `AcquireRepositoryLifecycleContext(ids)`: ids sorted by string, deduplicated, taken one at a time, all released on any failure | server/internal/storage/access/coordinator.go:148-174 |
| acquire-exclusive-location | `AcquireStorageLocationLifecycleContext` | server/internal/storage/access/coordinator.go:177-185 |
| acquire-shared-location-child | `AcquireStorageLocationChildLifecycleContext` | server/internal/storage/access/coordinator.go:188-196 |
| release | Idempotent release func | server/internal/storage/access/coordinator.go:418-430 |
| acquire-exclusive | acquire-exclusive-repository or acquire-exclusive-location: an exclusive lease on one Repository or Storage Location | server/internal/storage/access/coordinator.go:148-185 |
| acquire-shared | acquire-shared-location-child: a shared lease on a Storage Location for an operation on one of its Repositories | server/internal/storage/access/coordinator.go:188-196 |
| release-exclusive | release by the holder of an exclusive lease | server/internal/storage/access/coordinator.go:418-430 |
| release-shared | release by a holder of a shared lease | server/internal/storage/access/coordinator.go:418-430 |
| wait-timeout (or ctx-cancel) | A queued waiter's context ends; no deadline means 30s | server/internal/storage/access/coordinator.go:373-392 |
| crash-restart | All locks lost | server/internal/storage/access/coordinator.go:71-76 |

## Event aliases

| Event | Decided by column |
|---|---|
| acquire-exclusive-repository | acquire-exclusive |
| acquire-exclusive-location | acquire-exclusive |
| acquire-shared-location-child | acquire-shared |
| release | release-exclusive, release-shared (by what the caller holds) |
| wait-timeout / ctx-cancel | wait-timeout |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | acquire-exclusive | acquire-shared | release-exclusive | release-shared | wait-timeout (or ctx-cancel) | crash-restart |
| --- | --- | --- | --- | --- | --- | --- |
| free | -> exclusive-held — (no waiters) server/internal/storage/access/coordinator.go:366-370 | -> shared-held — server/internal/storage/access/coordinator.go:366-370 | refused(not-applicable) — resolved (undecided in the input): default: refuse (a release without a holder is unreachable). | refused(not-applicable) — resolved (undecided in the input): default: refuse (a release without a holder is unreachable). | -> free — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse (a release without a holder is unreachable). | -> free — server/internal/storage/access/coordinator.go:71-76 |
| shared-held | -> shared-held ; -> exclusive-held — queued, then -> exclusive-held when shared drops to 0 (FIFO) server/internal/storage/access/coordinator.go:371-372,444-464 | -> shared-held — if no waiters, else queued behind the waiter server/internal/storage/access/coordinator.go:366-372 | refused(not-applicable) — resolved (undecided in the input): default: refuse (a release without a holder is unreachable). | -> shared-held ; -> free ; -> exclusive-held — `shared-held` while other shared holders remain; at zero `free`, or `exclusive-held` when an exclusive waiter heads the queue: `releaseFunc` runs `putLocked` then `grantLocked` under one lock (amendment 332) server/internal/storage/access/coordinator.go:410-430,444-457 | -> shared-held ; -> free ; -> exclusive-held — waiter removed, and the shared waiters it kept behind it granted; a waiter that was granted before its wait returned and finds its deadline passed returns the lock (`release-shared` in the same step) and answers busy, then the next waiter is granted (amendment 106, remedy a: the old code, `if waiter.granted { lock.putLocked(mode) }`) server/internal/storage/access/coordinator.go:384-392 | -> free — server/internal/storage/access/coordinator.go:71-76 |
| exclusive-held | -> exclusive-held — queued server/internal/storage/access/coordinator.go:371-372 | -> exclusive-held ; -> shared-held — queued server/internal/storage/access/coordinator.go:371-372 | -> free ; -> exclusive-held ; -> shared-held — `free` with no waiter; else the head of the queue is granted in the same step: `exclusive-held` for an exclusive waiter, `shared-held` for the run of shared waiters at the head (`putLocked` then `grantLocked`, amendment 332) server/internal/storage/access/coordinator.go:410-430,444-464 | refused(not-applicable) — resolved (undecided in the input): default: refuse (a release without a holder is unreachable). | -> exclusive-held ; -> free ; -> shared-held — waiter removed; a waiter that was granted before its wait returned and finds its deadline passed returns the lock (`release-exclusive` in the same step) and answers busy, then the next waiter(s) are granted. A granted waiter never keeps the lock without returning from its acquisition (amendment 106, remedy a) server/internal/storage/access/coordinator.go:384-392 | -> free — server/internal/storage/access/coordinator.go:71-76 |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| free | release-exclusive | `refused(not-applicable)` | default: refuse (a release without a holder is unreachable). [input Open; questions.md F] |
| free | release-shared | `refused(not-applicable)` | default: refuse (a release without a holder is unreachable). [input Open; questions.md F] |
| free | wait-timeout | `-> free` | environment event with no caller to refuse: no effect. Default: refuse (a release without a holder is unreachable). [input Open; questions.md F] |
| shared-held | release-exclusive | `refused(not-applicable)` | default: refuse (a release without a holder is unreachable). [input Open; questions.md F] |
| exclusive-held | release-shared | `refused(not-applicable)` | default: refuse (a release without a holder is unreachable). [input Open; questions.md F] |
