# Decision: Requeue the jobs a forced stop left running, at startup, under a QueueDB ownership lock

Status: implemented 2026-11-29 (RA4). It adds to
[2026-08-30-catalog-truth-disposable-macro-queue.md](2026-08-30-catalog-truth-disposable-macro-queue.md)
and changes none of its clauses.

## Problem

A Server stopped without draining River (a kill, a crash, a power loss)
leaves the jobs it was running in River's `running` state. Nothing else ever
runs them: River's own stuck-job rescue picks them up only after
`RescueStuckJobsAfter` (one hour by default), and until then each one, being
unique by its macro arguments, makes the catalog scheduler skip the same work
as a duplicate. In the 2026-11 repository-access incident a forced restart
left 32 jobs running, and the library stalled for an hour after a restart
that had otherwise succeeded
([postmortem 0004](../postmortems/0004-repository-lease-deadlocks.md)).

A job in `running` cannot be told apart from a job a live River client is
running right now, so a requeue is safe only when no other process can be
running it. The catalog and QueueDB had no process-level ownership: runtime
ownership locks covered only Repository and Storage Location trees.

## Decision

The Server owns its QueueDB through an exclusive OS lock on
`<queue_path>.lock`, taken by `server/app.claimQueueOwnership` right after the
queue opens and before it is migrated (flock on Unix, LockFileEx on Windows,
through `storage.OSRepositoryLockProvider`). The claim waits at most 5 s; a lock
another process still holds fails startup, because two Servers must never
deliver one queue. The lock is released only after the queue closes; when a
River drain failed and its workers may still run, it stays held, so a restart
in the same process cannot requeue their jobs.

Holding the lock, and before the River client starts,
`queue.RequeueOrphanedJobs` rescues every `running` job the way River's
`JobRescuer` would, but at once: a job whose cancellation was requested
becomes `cancelled`, a job on its last attempt is `discarded`, and every other
job becomes `available` now, with the forced stop recorded as its attempt's
error and River's rescue count incremented. The attempt the forced stop
consumed still counts; the catalog re-derives any work a discarded delivery
leaves behind, as it does for every discarded delivery.

On a filesystem without reliable advisory locks (a network filesystem) the
ownership cannot be proved; the Server warns, skips the requeue, and leaves
orphans to River's rescue.

## Alternatives considered

**Shorten River's `RescueStuckJobsAfter`** — rejected. The rescuer runs while
the client runs and decides by age, so any horizon short enough to matter
after a restart also rescues a long legitimate job (a large transcode) that
is still running, and runs it twice.

**Delete QueueDB at every startup** — rejected. QueueDB is disposable, but
deleting it at every start loses snoozed and scheduled deliveries and River's
uniqueness history on every ordinary restart, to fix only the forced one.

**Requeue without an ownership proof** — rejected. Two Servers pointed at one
state directory would each requeue the other's live jobs and run them twice.

**Mark the jobs failed and let the catalog re-derive them** — rejected. A
discarded delivery is re-derived only on the next scheduler pass and loses
the job's attempt history; `available` keeps the same delivery and runs it as
soon as the client starts.
