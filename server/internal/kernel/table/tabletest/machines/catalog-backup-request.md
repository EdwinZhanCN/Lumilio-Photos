# catalog-backup-request

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/catalog-backup-request.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/backup` (the table is declared there with `table.New("catalog-backup-request", ...)`) |
| Kind | persisted |
| State lives in | catalog_backup_requests |
| Only writer | `backup/store.Requests` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | no instance exists (pseudo-state: the row or key is absent) | yes |  |  |
| pending | Receipt pending; request row present; job derived by the scheduler each pass | yes | no | PC:263-271; SC:430-454 |
| completed | Job returned success (a snapshot written, or a deliberate skip) and the coordinator applied the receipt | no | yes | PR:229-234; CH:625-653 |
| failed | UNKNOWN reachable: the receipt can be `failed` only if `ApplyOperationReceipt` is given a terminal error; the only production caller passes none | no | yes | PR:233; CH:641-643 |

Initial: `(none)`, `pending`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| E1 request_forced | `POST /api/v1/settings/backups`: receipt + request row, force=1, QoS interactive. | SB:122-127; PC:256-259 |
| E2 request_periodic | `BackupScheduler.Run`: one request per hour (immediately at start, then every tick), force=0, QoS maintenance. | SC:495-531; server/app/app.go:793-794 |
| E3 job_run_snapshot | Worker runs `Scheduler.Run(force)`: settings enabled and due (or forced), destination reachable, snapshot created, prune applied. | BS:27-71; PR:229-232 |
| E4 job_run_skipped | Same call returns nil without a snapshot: bootstrap not ready, backup disabled, interval not elapsed, or destination unreachable on a non-forced run. | BS:34-62,64-70 |
| E5 job_run_error | Same call errors: readiness or settings read error, forced run with unreachable destination, snapshot error, prune error. | BS:33-34,45-46,63-65,68-71 |
| E6 receipt_applied | Coordinator `ApplyOperationReceipt` (kind `backup`). | PR:233; CH:625-653 |
| E7 job_attempts_exhausted | River discards the job after 8 attempts. | server/internal/work/jobs/macro.go:10-12 |
| E8 restart | Restart with pending receipts. | SC:430-454 |
| E9 duplicate_delivery | A second job for the same receipt acknowledges after the first. | CH:645-651 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | E1 request_forced | E2 request_periodic | E3 job_run_snapshot | E4 job_run_skipped | E5 job_run_error |
| --- | --- | --- | --- | --- | --- |
| (none) | -> pending — PC:263-271 | -> pending — PC:263-271 | refused(no receipt: no job exists) | refused(no receipt) | refused(no receipt) |
| pending | refused(each request is a new receipt; PK) — MIG:346 | refused(new receipt each hour; independent) — MIG:346 | -> completed — (via E6) PR:233; CH:645 | -> completed — (via E6; a skip counts as success) PR:231-233 | -> pending — (job retried by River; receipt untouched) PR:230-232 |
| completed | refused(PK) | refused(PK) | -> completed — resolved (undecided in the input): default: nothing to do. | -> completed — a second delivery of a settled request (E9) returns at once (`queue-job` E12), whether its run would have written or skipped; nothing to do, as `x E3` (amendment 253; was refused by the default of questions.md F) | -> completed — resolved (undecided in the input): default: nothing to do. |
| failed | refused(PK) | refused(PK) | -> failed — resolved (undecided in the input): default: nothing to do. | -> failed — as `completed` (amendment 253) | -> failed — resolved (undecided in the input): default: nothing to do. |

| State | E6 receipt_applied | E7 job_attempts_exhausted | E8 restart | E9 duplicate_delivery |
| --- | --- | --- | --- | --- |
| (none) | refused(OutcomeStale) — CH:631-634 | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. |
| pending | -> completed — CH:645 | -> pending — (a new job is derived next pass: discarded is not an active unique state) SC:430-454; server/internal/work/jobs/types.go:14-22 | -> pending — SC:430-454 | -> pending — (first delivery completes; later ones see `state<>'pending'`) CH:645-651 |
| completed | refused(OutcomeDuplicate) — CH:649-651 | -> completed — resolved (undecided in the input): default: nothing to do. | -> completed | refused(OutcomeDuplicate) — CH:649-651 |
| failed | refused(OutcomeDuplicate) — CH:649-651 | -> failed — resolved (undecided in the input): default: nothing to do. | -> failed | refused(OutcomeDuplicate) — CH:649-651 |

## Unreachable states

No cell of this table leads to these states from an initial state. They stay declared because the HTTP contract or the catalog can hold the value (questions.md A7); every event in them is decided above.

- `failed`

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| completed | E3 job_run_snapshot | `-> completed` | default: nothing to do. [input Open; questions.md F] |
| completed | E4 job_run_skipped | `-> completed` | a second delivery of a settled request returns at once (`queue-job` E12); nothing to do, as `x E3` (amendment 253) |
| completed | E5 job_run_error | `-> completed` | default: nothing to do. [input Open; questions.md F] |
| failed | E3 job_run_snapshot | `-> failed` | default: nothing to do. [input Open; questions.md F] |
| failed | E4 job_run_skipped | `-> failed` | as `completed` (amendment 253) |
| failed | E5 job_run_error | `-> failed` | default: nothing to do. [input Open; questions.md F] |
| (none) | E7 job_attempts_exhausted | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E8 restart | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E9 duplicate_delivery | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| completed | E7 job_attempts_exhausted | `-> completed` | default: nothing to do. [input Open; questions.md F] |
| failed | E7 job_attempts_exhausted | `-> failed` | default: nothing to do. [input Open; questions.md F] |
