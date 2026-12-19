# queue-database

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/queue-database.md` (old server at `44d47d07`). The mechanism is replaced: see "Why this table differs" below |
| Owner | `internal/work` (the table is declared there with `table.New("queue-database", ...)`) |
| Kind | memory |
| State lives in | the process lock `<database.path>.lock` and the lifetime of `work.Ledger` (no queue file) |
| Only writer | `app.Generation` |
| Serialized by | one goroutine owns the value (DESIGN 6.5) |

## What the table describes

Delivery state lives in memory (`queue-job`, `work.Ledger`), so there is no
queue file. What the machine describes is what an operator can observe: one
server process owns one catalog, a second one fails to start within 5 s, and a
stopped server leaves no delivery `running` (INV-66, INV-67). The ownership
lock is `<database.path>.lock`, because the thing two servers must not share is
the catalog. The events of a queue file (open, integrity failure, migration,
requeue, plan reset) have no counterpart and are listed under "Retired events".

## States

| State | Meaning | Initial? | Terminal? |
| --- | --- | --- | --- |
| unowned | the process holds no ownership lock; no ledger exists | yes | no |
| owned | this process holds the exclusive OS lock on `<database.path>.lock`; the ledger is empty; nothing is delivered yet | no | no |
| open_unproven | the filesystem has no reliable lock (`ErrLockUnsupported`): the server runs without proof of ownership and logs a warning at every start | no | no |
| running | the deriver and the dispatcher of this run generation are started | no | no |
| draining | the generation is ending: no new delivery starts, running workers are given the drain budget | no | no |
| closed | the generation has ended and its ledger is discarded; the lock stays held until the process exits or the next generation starts | no | yes per generation |

Initial: `unowned`.

## Events

| Event | Trigger |
| --- | --- |
| E3 claim_lock | startup takes the exclusive lock, waiting at most 5 s (`wait.Budget` `ProcessLock`) |
| E4 lock_held_elsewhere | another process still holds the lock after 5 s |
| E5 filesystem_without_locks | the lock call answers that the filesystem cannot lock |
| E8 start_dispatch | startup recovery has finished (DESIGN 8.2) and the generation starts the deriver and the dispatcher |
| E9 shutdown | the run generation ends: SIGTERM, a restore restart, or a fatal error |
| E10 drain_failed | a worker is still running when the drain budget, the rest of `wait.Budget` `Shutdown` (DESIGN 8.3), is spent |
| E14 drain_done | every worker of the generation returned within the drain budget (or none was running); the deriver and the dispatcher have stopped |
| E12 next_generation | a restore restart starts the next run generation in the same process |
| E13 crash | the process dies |

## Retired events

| Old event | Why it has no cell |
| --- | --- |
| E1 open | no queue file |
| E2 integrity_failure | no queue file |
| E6 migrate | no queue schema |
| E7 requeue | the ledger is empty at every start; the deriver derives all work from catalog facts |
| E11 plan_reset | never existed in the old code either (input: negative search) |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | E3 claim_lock | E4 lock_held_elsewhere | E5 filesystem_without_locks | E8 start_dispatch |
| --- | --- | --- | --- | --- |
| unowned | -> owned — the lock is taken before the catalog is opened for writing | refused(startup fails: another server may be running on this catalog) — the process exits non-zero; nothing was written (INV-67) | -> open_unproven — warning logged; startup continues | refused(not-applicable) — dispatch never starts before ownership is decided |
| owned | refused(already owned) — one claim per process | refused(not-applicable) — the lock is held by this process | refused(not-applicable) — the lock call already succeeded | -> running |
| open_unproven | refused(not-applicable) — the claim already answered unsupported | refused(not-applicable) — no lock exists to be held | -> open_unproven — the same answer again | -> running — with the warning repeated |
| running | refused(already owned) | refused(not-applicable) | refused(not-applicable) | refused(already started) |
| draining | refused(already owned) | refused(not-applicable) | refused(not-applicable) | refused(generation is ending) |
| closed | refused(already owned) — the lock is kept across generations of one process | refused(not-applicable) | refused(not-applicable) | refused(generation has ended) — a new generation starts with E12 |

| State | E9 shutdown | E10 drain_failed | E14 drain_done | E12 next_generation | E13 crash |
| --- | --- | --- | --- | --- | --- |
| unowned | -> unowned — nothing to stop | refused(not-applicable) | refused(not-applicable) — nothing was started | refused(not-applicable) — ownership is decided first | -> unowned |
| owned | -> closed — startup failed after the claim, or stopped before dispatch | refused(not-applicable) — nothing is running | refused(not-applicable) — dispatch never started; E9 goes straight to closed | refused(not-applicable) | -> unowned — the OS releases the lock |
| open_unproven | -> closed | refused(not-applicable) | refused(not-applicable) — dispatch never started; E9 goes straight to closed | refused(not-applicable) | -> unowned |
| running | -> draining — new deliveries stop; running ones get the drain budget, the rest of `wait.Budget` `Shutdown` (DESIGN 8.3) | refused(not-applicable) — only a drain can fail | refused(not-applicable) — a drain begins with E9 | refused(generation is running) | -> unowned — the ledger is lost with the process; the next start derives every delivery again |
| draining | -> draining — idempotent | -> closed — the contexts of the remaining workers are cancelled and the generation's Writer is stopped, so whatever they submit later is refused (`commit-coordinator`: stopped x submit); the count of abandoned workers is logged; the lock stays held, as in the old server | -> closed — no delivery runs; the ledger is discarded; the lock stays held for the next generation (legacy: server/app/app.go:1058-1066, stopRiverQueue :1409-1411; amendment 489) | refused(generation is draining) | -> unowned |
| closed | -> closed — idempotent | refused(not-applicable) | refused(not-applicable) — the drain has ended | -> owned ; -> open_unproven — the same process keeps its lock (or its lack of one) and starts with an empty ledger | -> unowned |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| every state | every event | as written above | design decision: the queue file is replaced by an in-memory ledger (DESIGN 7.2; questions.md A1). The 52 undecided cells of the input matrix belong to the file states and retired events and have no counterpart |
