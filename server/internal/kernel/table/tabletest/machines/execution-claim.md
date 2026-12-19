# execution-claim

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/execution-claim.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/work` (the table is declared there with `table.New("execution-claim", ...)`) |
| Kind | memory |
| State lives in | work.Governor |
| Only writer | `work.Governor` |
| Serialized by | one `cell.Cell` (leaf critical section, no wait inside; DESIGN 6.4) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | no instance exists (pseudo-state: the row or key is absent) | yes |  |  |
| waiting | Request is in `waiters`; no resources held | no | no | GV:157 |
| admitted | Resources added to `inUse`; caller holds a release function | no | no | GV:145-150,205-209 |
| released | Resources returned (release is `sync.Once`-guarded) | no | yes | GV:184-195 |
| canceled | Waiter's context ended before admission; `canceled=true`, removed lazily | no | yes | GV:167-182,215-223 |
| rejected | Wait queue full (`len(waiters) >= maxWait`), `ErrWaitQueueFull` | no | yes | GV:151-155 |
| invalid | Request exceeds total capacity, or invalid resources; error returned, no accounting | no | yes | GV:135-137 |

Initial: `(none)`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| E1 acquire_fits_no_waiters | `Acquire` with no waiters and the vector fits in free capacity. | GV:145-150 |
| E2 acquire_must_wait | `Acquire` where free capacity does not fit or waiters exist, and the queue is not full. | GV:156-166 |
| E3 acquire_queue_full | `Acquire` while `len(waiters) >= maxWait`. | GV:151-155 |
| E4 acquire_oversize | Request exceeds total capacity or has a negative component. | GV:135-137 |
| E5 acquire_ctx_done_early | Context already done at entry; `canceled++`. | GV:138-144 |
| E6 admit_scan | Another claim's release or a cancel calls `admitLocked`, and `Acquire` itself, right after it queued a waiter (GV:161; amendment 490): the first admissible waiter (FIFO per blocked resource, backfill for independent resources, a higher class may bypass a blocked lower-class head, ties go to the highest class). | GV:196-259 |
| E7 release | Caller invokes the release function (once). | GV:184-195 |
| E8 ctx_done_while_waiting | Waiter's context ends. | GV:167-182 |
| E9 work_panic | The `Engine.Run` callback panics: recovered into an error and the deferred release still runs. | GV:321-339 |
| E10 restart | Process restart. | (in-memory) |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | E1 acquire_fits_no_waiters | E2 acquire_must_wait | E3 acquire_queue_full | E4 acquire_oversize | E5 acquire_ctx_done_early |
| --- | --- | --- | --- | --- | --- |
| (none) | -> admitted — GV:145-150 | -> waiting — GV:156-166 | -> rejected — GV:151-155 | -> invalid — GV:135-137 | -> canceled — GV:138-144 (never queued; counter only) |
| waiting | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse |
| admitted | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse |
| released | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse |
| canceled | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse |
| rejected | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse |
| invalid | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse |

| State | E6 admit_scan | E7 release | E8 ctx_done_while_waiting | E9 work_panic | E10 restart |
| --- | --- | --- | --- | --- | --- |
| (none) | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> (none) — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse | -> (none) — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |
| waiting | -> admitted ; -> waiting — when it is admissible GV:196-213,225-259; else stays waiting; amendment 156; the model's `Cell` (specs/execution-claim/ExecutionClaim.tla) is `{admitted, waiting}` | refused(holds no resources) | -> canceled — GV:174-180 | -> waiting — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse | -> (none) — (claim vanishes) |
| admitted | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> released — GV:184-195 | -> released — (if admission raced the cancellation, the already-admitted resources are released immediately and ctx error returned) GV:168-173 | -> released — GV:321-339 | -> (none) |
| released | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(release is idempotent: second call is a no-op) — GV:184-186 | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> released — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse | -> released — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |
| canceled | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(already canceled) | -> canceled — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse | -> canceled — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |
| rejected | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> rejected — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse | -> rejected — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |
| invalid | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> invalid — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse | -> invalid — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| waiting | E1 acquire_fits_no_waiters | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| waiting | E2 acquire_must_wait | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| waiting | E3 acquire_queue_full | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| waiting | E4 acquire_oversize | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| waiting | E5 acquire_ctx_done_early | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| admitted | E1 acquire_fits_no_waiters | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| admitted | E2 acquire_must_wait | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| admitted | E3 acquire_queue_full | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| admitted | E4 acquire_oversize | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| admitted | E5 acquire_ctx_done_early | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| released | E1 acquire_fits_no_waiters | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| released | E2 acquire_must_wait | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| released | E3 acquire_queue_full | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| released | E4 acquire_oversize | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| released | E5 acquire_ctx_done_early | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| canceled | E1 acquire_fits_no_waiters | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| canceled | E2 acquire_must_wait | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| canceled | E3 acquire_queue_full | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| canceled | E4 acquire_oversize | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| canceled | E5 acquire_ctx_done_early | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| rejected | E1 acquire_fits_no_waiters | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| rejected | E2 acquire_must_wait | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| rejected | E3 acquire_queue_full | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| rejected | E4 acquire_oversize | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| rejected | E5 acquire_ctx_done_early | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| invalid | E1 acquire_fits_no_waiters | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| invalid | E2 acquire_must_wait | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| invalid | E3 acquire_queue_full | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| invalid | E4 acquire_oversize | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| invalid | E5 acquire_ctx_done_early | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| (none) | E6 admit_scan | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| (none) | E7 release | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| (none) | E8 ctx_done_while_waiting | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| (none) | E9 work_panic | `-> (none)` | environment event with no caller to refuse: no effect. Default: refuse [input Open; questions.md F] |
| (none) | E10 restart | `-> (none)` | environment event with no caller to refuse: no effect. Default: refuse [input Open; questions.md F] |
| waiting | E9 work_panic | `-> waiting` | environment event with no caller to refuse: no effect. Default: refuse [input Open; questions.md F] |
| admitted | E6 admit_scan | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| released | E6 admit_scan | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| released | E8 ctx_done_while_waiting | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| released | E9 work_panic | `-> released` | environment event with no caller to refuse: no effect. Default: refuse [input Open; questions.md F] |
| released | E10 restart | `-> released` | environment event with no caller to refuse: no effect. Default: refuse [input Open; questions.md F] |
| canceled | E6 admit_scan | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| canceled | E7 release | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| canceled | E9 work_panic | `-> canceled` | environment event with no caller to refuse: no effect. Default: refuse [input Open; questions.md F] |
| canceled | E10 restart | `-> canceled` | environment event with no caller to refuse: no effect. Default: refuse [input Open; questions.md F] |
| rejected | E6 admit_scan | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| rejected | E7 release | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| rejected | E8 ctx_done_while_waiting | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| rejected | E9 work_panic | `-> rejected` | environment event with no caller to refuse: no effect. Default: refuse [input Open; questions.md F] |
| rejected | E10 restart | `-> rejected` | environment event with no caller to refuse: no effect. Default: refuse [input Open; questions.md F] |
| invalid | E6 admit_scan | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| invalid | E7 release | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| invalid | E8 ctx_done_while_waiting | `refused(not-applicable)` | default: refuse [input Open; questions.md F] |
| invalid | E9 work_panic | `-> invalid` | environment event with no caller to refuse: no effect. Default: refuse [input Open; questions.md F] |
| invalid | E10 restart | `-> invalid` | environment event with no caller to refuse: no effect. Default: refuse [input Open; questions.md F] |
