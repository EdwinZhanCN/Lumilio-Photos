# repository-access-barrier

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/repository-access-barrier.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/repofs` (the table is declared there with `table.New("repository-access-barrier", ...)`) |
| Kind | memory |
| State lives in | access.Gate per repository and per location |
| Only writer | `access.Coordinator` |
| Serialized by | one `cell.Cell` (leaf critical section, no wait inside; DESIGN 6.4) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| open-idle | `maintenance == 0`, `inFlight == 0` | yes | no | server/internal/storage/access/coordinator.go:78-86 |
| open-busy | `maintenance == 0`, `inFlight > 0` | no | no | server/internal/storage/access/coordinator.go:118 |
| barrier-draining | `maintenance > 0`, `inFlight > 0`; no new handle admitted | no | no | server/internal/storage/access/coordinator.go:114-117,281-306 |
| barrier-drained | `maintenance > 0`, `inFlight == 0` | no | no | server/internal/storage/access/coordinator.go:291-293 |

Initial: `open-idle`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| admit-handle | `AdmitHandle`, called when a repository file handle is opened. Its first check is the handle's cutover: a `repofs.Repo` whose `Cutover.Seq()` is below the gate's `committed` sequence (the value `Barrier.Commit` recorded for this Repository) is refused `ErrBusy` whatever the counts, and the gate is unchanged. `committed` is no state of this table, so each cell names the refusal (DESIGN 11, amendments 530, 532) | server/internal/storage/access/coordinator.go:111-130; server/internal/storage/repository_fs.go:124; DESIGN 11 (amendment 530: no old line, the old coordinator had no generation) |
| release-handle | The idempotent release returned by admit | server/internal/storage/access/coordinator.go:119-129 |
| enter-barrier | `EnterMaintenance` / `EnterStorageLocationMaintenance` | server/internal/storage/access/coordinator.go:209-247 |
| drain | `DrainContext`: wait for `inFlight == 0`, bounded by ctx or `RepositoryLeaseWait` (30s) | server/internal/storage/access/coordinator.go:24,253-279 |
| drain-timeout | Drain context ends first: `ErrRepositoryBusy`; barrier stays entered | server/internal/storage/access/coordinator.go:272-276 |
| leave-barrier | `MaintenanceBarrier.Leave`, idempotent | server/internal/storage/access/coordinator.go:310-327 |
| location-check | A handle whose row names a barriered Storage Location is refused. The state of this column is the **Location's** gate, which counts no handles (`maintenance` only), decided in the same admission as `admit-handle` on the Repository's gate, before it (`repofs.Repo.Location`, `Admitter.Admit(repo Repo)`; DESIGN 11, amendment 433). It is taken before the cutover and `admit-handle`, and so before `repository-reachability` `handle-open`, which `core.run` decides after the admission (amendment 529). The old open decided the row's reachability first (server/internal/storage/repository_fs.go:134-143). This is accepted in DESIGN 11 ("Not carried over"), and the judge cannot see it (QUESTIONS C7) (amendment 532) | server/internal/storage/access/coordinator.go:136-142; server/internal/storage/repository_fs.go:140 |
| crash-restart | All gates lost; nothing persisted in this machine | server/internal/storage/access/coordinator.go:71-76 |
| repository-deleted | UNKNOWN: gates are never removed from the maps | server/internal/storage/access/coordinator.go:78-94 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | admit-handle | release-handle | enter-barrier | drain | drain-timeout | leave-barrier | location-check | crash-restart |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| open-idle | refused(ErrRepositoryBusy: stale cutover, the handle's sequence is below the Repository's committed one) ; -> open-busy — the cutover first (DESIGN 11, amendment 530; INV-52; no old line: the old open re-read the row under the counted handle, server/internal/storage/repository_fs.go:103-108,124-133); otherwise -> open-busy server/internal/storage/access/coordinator.go:118 (amendment 532) | refused(not-applicable) — resolved (undecided in the input): default: refuse (release with no handle open and similar are unreachable by construction). | -> barrier-drained — server/internal/storage/access/coordinator.go:233-236 | refused(not applicable: returns nil, no barrier yet) — server/internal/storage/access/coordinator.go:253-257 | -> open-idle — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse (release with no handle open and similar are unreachable by construction). | refused(not-applicable) — resolved (undecided in the input): default: refuse (release with no handle open and similar are unreachable by construction). | -> open-idle — (handle admitted) server/internal/storage/repository_fs.go:140 | -> open-idle — server/internal/storage/access/coordinator.go:71-76 |
| open-busy | refused(ErrRepositoryBusy: stale cutover, the handle's sequence is below the Repository's committed one) ; -> open-busy — the cutover first, as in open-idle; otherwise (inFlight+1) server/internal/storage/access/coordinator.go:118 (amendment 532) | -> open-busy ; -> open-idle — `open-busy` (inFlight-1), or `open-idle` when it reaches zero (amendment 332) server/internal/storage/access/coordinator.go:123-127 | -> barrier-draining — server/internal/storage/access/coordinator.go:233-236 | refused(not-applicable) — resolved (undecided in the input): default: refuse (release with no handle open and similar are unreachable by construction). | -> open-busy — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse (release with no handle open and similar are unreachable by construction). | refused(not-applicable) — resolved (undecided in the input): default: refuse (release with no handle open and similar are unreachable by construction). | -> open-busy — server/internal/storage/repository_fs.go:140 | -> open-idle — server/internal/storage/access/coordinator.go:71-76 |
| barrier-draining | refused(ErrRepositoryBusy: a stale cutover first, then "repository is under maintenance") — the cutover first (DESIGN 11, amendment 530); then server/internal/storage/access/coordinator.go:114-116 (amendment 532) | -> barrier-draining ; -> barrier-drained — -> barrier-draining, or barrier-drained when the last handle closes (closes `idle`) server/internal/storage/access/coordinator.go:123-127 | -> barrier-draining — (maintenance+1) server/internal/storage/access/coordinator.go:233-236 | -> barrier-drained — when idle closes server/internal/storage/access/coordinator.go:265-270 | -> barrier-draining — (gives up; barrier stays entered) server/internal/storage/access/coordinator.go:272-276 | -> open-busy ; -> barrier-draining — `open-busy` when the last barrier leaves; `barrier-draining` while another barrier is entered (`maintenance` > 1 after `enter-barrier`, decremented by one: server/internal/storage/access/coordinator.go:320-326) (amendment 253) | refused(ErrRepositoryBusy) — server/internal/storage/repository_fs.go:140 | -> open-idle — server/internal/storage/access/coordinator.go:71-76 |
| barrier-drained | refused(ErrRepositoryBusy: a stale cutover first, then the barrier) — the cutover first (DESIGN 11, amendment 530); then server/internal/storage/access/coordinator.go:114-116 (amendment 532) | refused(not-applicable) — resolved (undecided in the input): default: refuse (release with no handle open and similar are unreachable by construction). | -> barrier-drained — (maintenance+1) server/internal/storage/access/coordinator.go:233-236 | -> barrier-drained — (returns nil at once) server/internal/storage/access/coordinator.go:294-306 | -> barrier-drained — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse (release with no handle open and similar are unreachable by construction). | -> open-idle ; -> barrier-drained — `open-idle` when the last barrier leaves; `barrier-drained` while another is entered (server/internal/storage/access/coordinator.go:310-327) (amendment 253) | refused(ErrRepositoryBusy) — server/internal/storage/repository_fs.go:140 | -> open-idle — server/internal/storage/access/coordinator.go:71-76 |

Added columns: events the input declares without a matrix column.

| State | repository-deleted |
| --- | --- |
| open-idle | -> open-idle — added column: gates are not removed (harmless; input Open) |
| open-busy | -> open-busy — added column: gates are not removed (harmless; input Open) |
| barrier-draining | -> barrier-draining — added column: gates are not removed (harmless; input Open) |
| barrier-drained | -> barrier-drained — added column: gates are not removed (harmless; input Open) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| open-idle | release-handle | `refused(not-applicable)` | default: refuse (release with no handle open and similar are unreachable by construction). [input Open; questions.md F] |
| open-idle | drain-timeout | `-> open-idle` | environment event with no caller to refuse: no effect. Default: refuse (release with no handle open and similar are unreachable by construction). [input Open; questions.md F] |
| open-idle | leave-barrier | `refused(not-applicable)` | default: refuse (release with no handle open and similar are unreachable by construction). [input Open; questions.md F] |
| open-busy | drain | `refused(not-applicable)` | default: refuse (release with no handle open and similar are unreachable by construction). [input Open; questions.md F] |
| open-busy | drain-timeout | `-> open-busy` | environment event with no caller to refuse: no effect. Default: refuse (release with no handle open and similar are unreachable by construction). [input Open; questions.md F] |
| open-busy | leave-barrier | `refused(not-applicable)` | default: refuse (release with no handle open and similar are unreachable by construction). [input Open; questions.md F] |
| barrier-drained | release-handle | `refused(not-applicable)` | default: refuse (release with no handle open and similar are unreachable by construction). [input Open; questions.md F] |
| barrier-drained | drain-timeout | `-> barrier-drained` | environment event with no caller to refuse: no effect. Default: refuse (release with no handle open and similar are unreachable by construction). [input Open; questions.md F] |
| open-idle | repository-deleted | `-> open-idle` | column added (the input declares the event and has no column for it): gates are not removed (harmless; input Open) |
| open-busy | repository-deleted | `-> open-busy` | column added (the input declares the event and has no column for it): gates are not removed (harmless; input Open) |
| barrier-draining | repository-deleted | `-> barrier-draining` | column added (the input declares the event and has no column for it): gates are not removed (harmless; input Open) |
| barrier-drained | repository-deleted | `-> barrier-drained` | column added (the input declares the event and has no column for it): gates are not removed (harmless; input Open) |
