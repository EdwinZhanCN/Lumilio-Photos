# runtime-storage-ownership

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/runtime-storage-ownership.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/repofs` (the table is declared there with `table.New("runtime-storage-ownership", ...)`) |
| Kind | memory |
| State lives in | access.Ownership (OS lock files held per registered path). An instance is one lock file (its identity, `os.SameFile`), keyed by the path it is held under: `follow-moved-tree` is the claim of a new key that finds the held lock file of an old key, so it fires in `held` (the lock file's state) and re-keys it; the new key has no instance of its own (amendment 253) |
| Only writer | `access.Coordinator` |
| Serialized by | one `cell.Cell` (leaf critical section, no wait inside; DESIGN 6.4) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| ownership-off | `ownershipOn == false`: nothing enforced, every claim is a no-op | yes | no | server/internal/storage/runtime_storage_ownership.go:112-120 |
| unclaimed | Ownership on, the key is not in the map | no | no | server/internal/storage/runtime_storage_ownership.go:121-123 |
| held | Key in the map with its release func and lock-file identity | no | no | server/internal/storage/runtime_storage_ownership.go:147-152 |

Initial: `ownership-off`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| acquire-all | `AcquireRuntimeStorageOwnership` at boot: claims every active repository whose directory exists, sorted by path | server/internal/storage/runtime_storage_ownership.go:22-57; server/app/app.go:471 |
| claim | `claimRuntimeStoragePath` from create, attach, reconnect, move, setup, recovery. Taken, and released, under the lifecycle lease of the Repository or Storage Location it names (DESIGN 6.6, amendment 126); boot's acquire-all runs before any lease can be taken (DESIGN 8.2 step 2) | server/internal/storage/runtime_storage_ownership.go:112-154; server/internal/storage/repo_manager.go:346,398,649,667 |
| claim-contended | Lock held by another process. The claim is one non-blocking try (`LOCK_NB`), at boot and everywhere else, inside the cell and without a deadline (DESIGN 6.6 row 1: "no: try once"). The old server waited up to 5 s inside `ownershipMu` unless the context had a deadline, and only its boot probe made one immediate try. That wait is not carried over (amendment 159; model mutant `M07_claim_waits_in_cell`) | server/internal/storage/runtime_storage_ownership.go:62-66,139-146 |
| follow-moved-tree | The lock file at the new path is the same file already held: the held entry is re-keyed | server/internal/storage/runtime_storage_ownership.go:125-137 |
| release-all | `access.Coordinator.ReleaseAll(access.Quiesced, run.Joined)` at the end of every generation, after the loops, the deriver and the dispatcher stopped and the generation's `run.Group` was joined, right before the writer stops (DESIGN 8.3): every lock file closed in reverse key order (amendments 158, 252). There is no refusal: the call cannot be written before `Quiesce` returned `nil`, because `access.Quiesced` is returned only by it, nor after a join that did not complete, because `run.Joined` is made only by a `Group.Wait` that saw every goroutine (HTTP handlers included) return; without both the process ends without a release and the OS drops the locks (`process-exit`; amendment 333). The old server deferred the returned release func to the end of its run, after the HTTP drain and the queue stop (app.go:472-476, :1053-1058) | server/internal/storage/runtime_storage_ownership.go:156-170 |
| detach | Detach of the Repository releases the claim of its path, under the detach's lifecycle lease (accepted open item, questions.md E; amendment 126). The old server held it until the process ended | server/internal/storage/repo_manager.go:928-1117 |
| undo-release | The undo of a failed operation releases the claim it took (`unclaimed x claim -> held`), under the same lease (amendment 127) | DESIGN 6.8; server/internal/storage/repo_manager.go:801-818 (the old undo kept it) |
| process-exit | OS drops advisory locks | UNKNOWN: relies on the native lock adapter (`rm.locks().Acquire`), not read |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | acquire-all | claim | claim-contended | follow-moved-tree | release-all | process-exit |
| --- | --- | --- | --- | --- | --- | --- |
| ownership-off | -> unclaimed — (map created, then claims) server/internal/storage/runtime_storage_ownership.go:22-30 | -> ownership-off — (no-op, nothing locked) server/internal/storage/runtime_storage_ownership.go:116-118 | refused(not-applicable) — resolved (undecided in the input): default: refuse (or no-op for ownership-off). | refused(not-applicable) — resolved (undecided in the input): default: refuse (or no-op for ownership-off). | -> ownership-off — nothing is held: a generation that ended before step 2; the generation end calls `ReleaseAll` unconditionally (amendment 158; was refused by the default of questions.md F) | -> ownership-off |
| unclaimed | refused(error "runtime storage ownership is already active"; a generation's step 2 starts from `ownership-off` because the previous generation's end released all, amendment 158) — server/internal/storage/runtime_storage_ownership.go:23-27 | -> held — server/internal/storage/runtime_storage_ownership.go:144-152 | -> unclaimed — at once, no wait (amendment 159); at boot the repository is set to reachability `offline` and boot continues, elsewhere the operation fails server/internal/storage/runtime_storage_ownership.go:62-76,144-146 | refused(not-applicable) — resolved (undecided in the input): default: refuse (or no-op for ownership-off). | -> ownership-off — server/internal/storage/runtime_storage_ownership.go:156-170 | -> ownership-off |
| held | refused(already active) — server/internal/storage/runtime_storage_ownership.go:23-27 | -> held — (no-op, key exists) server/internal/storage/runtime_storage_ownership.go:121-123. Taken under the lease of what it names, so no detach of the same path releases the key between this no-op and the operation's work (amendment 126) | refused(not-applicable) — resolved (undecided in the input): default: refuse (or no-op for ownership-off). | -> held — (re-keyed to the new path) server/internal/storage/runtime_storage_ownership.go:125-137 | -> ownership-off — server/internal/storage/runtime_storage_ownership.go:156-170 | -> ownership-off — (lock dropped by the OS) |

Added columns: events the input declares without a matrix column.

| State | detach | undo-release |
| --- | --- | --- |
| ownership-off | -> ownership-off — added column: accepted open item (questions.md E): the claim of a path is released when its Repository is detached; the old server held it until the process ended | -> ownership-off — added column: nothing is locked (amendment 127) |
| unclaimed | -> unclaimed — added column: accepted open item (questions.md E): the claim of a path is released when its Repository is detached; the old server held it until the process ended | -> unclaimed — added column: nothing is held; no effect (amendment 127) |
| held | -> unclaimed — added column: accepted open item (questions.md E): the claim of a path is released when its Repository is detached; the old server held it until the process ended. Released under the detach's lifecycle lease (amendment 126) | -> unclaimed ; -> held — added column: the undo releases the claim only when this operation took it (`unclaimed x claim -> held`); a claim that was a no-op (the key was the registration's) stays held (amendment 127) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| ownership-off | claim-contended | `refused(not-applicable)` | default: refuse (or no-op for ownership-off). [input Open; questions.md F] |
| ownership-off | follow-moved-tree | `refused(not-applicable)` | default: refuse (or no-op for ownership-off). [input Open; questions.md F] |
| ownership-off | release-all | `-> ownership-off` | no-op: the generation end calls `ReleaseAll` whether or not step 2 ran (amendment 158) [input Open; questions.md F] |
| unclaimed | follow-moved-tree | `refused(not-applicable)` | default: refuse (or no-op for ownership-off). [input Open; questions.md F] |
| held | claim-contended | `refused(not-applicable)` | default: refuse (or no-op for ownership-off). [input Open; questions.md F] |
| ownership-off | detach | `-> ownership-off` | column added (the input declares the event and has no column for it): accepted open item (questions.md E): the claim of a path is released when its Repository is detached; the old server held it until the process ended |
| unclaimed | detach | `-> unclaimed` | column added (the input declares the event and has no column for it): accepted open item (questions.md E): the claim of a path is released when its Repository is detached; the old server held it until the process ended |
| held | detach | `-> unclaimed` | column added (the input declares the event and has no column for it): accepted open item (questions.md E): the claim of a path is released when its Repository is detached; the old server held it until the process ended |
| ownership-off | undo-release | `-> ownership-off` | column added by amendment 127: nothing is locked |
| unclaimed | undo-release | `-> unclaimed` | column added by amendment 127: nothing is held; no effect |
| held | undo-release | `-> unclaimed ; -> held` | column added by amendment 127: an operation's undo releases the claim it took, under its lease; a no-op claim stays held |
