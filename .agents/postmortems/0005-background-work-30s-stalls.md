# Postmortem 0005: Background work stalled for 30 seconds between steps

## Executive summary

Since the move to the disposable macro QueueDB (shipped in
`v26.1.0-beta.1`), background work could sit idle for up to 30 seconds
between steps. That is the length of both River's fetch poll and the
catalog scheduler's periodic pass. Three wakes were missing:

- River dropped an insert notification that came within 100 ms of another.
- A request skipped as a duplicate of a running job waited until the next
  periodic pass.
- Deferred work had no wake when it fell due: a settle scan's `not_before`
  or an asset stage's `retry_after`.

Nothing was lost; work was only late, so every test still passed, just
slowly. The `server/app` package took 454 s on the reference host, and the
blackbox waits allowed one to three minutes. Each wake now exists and has a
regression test that fails without it. The package now runs in about 121 s.

## What broke

- **Jobs inserted back to back.** With the riversqlite driver, River's
  notification limiter sends at most one insert notification per queue for
  each fetch cooldown (100 ms). A job inserted within that window after
  another, such as the second step of a scan or a stage requested by the
  first, was invisible to the producer until its 30 s fetch poll. Traces
  showed jobs inserted 14–21 ms after a notification waiting 29.6 s while
  `available`. Our continuation wake already announced short snoozes, but
  not inserts.
- **Requests skipped as duplicates.** Macro jobs are unique by their
  arguments over active states. A rescan requested while that Repository's
  scan job was still `running` was skipped as a duplicate. Nothing wakes
  the scheduler when that job finishes, because River's state change is not
  a catalog commit. The queued scan therefore waited for the 30 s tick. The
  in-place edit acceptance test took 62 s because of this; it now takes
  2.2 s.
- **Deferred work.** The scheduler skips a queued scan whose `not_before`
  is in the future, and an asset stage whose `retry_after` is in the
  future. Nothing commits when that time arrives, so the work started on
  the next periodic pass, up to 30 s late. This was the remaining 30 s in
  `TestPrivateStateOfAnOpenedRepositoryIsRecoverable` and in
  `TestLeftoverPrimaryIsAdoptedDuringSetup`.

Users saw this as slow convergence after uploads, edits, scans, and
retries. Correctness was not affected: the catalog stayed authoritative, and
the periodic passes always caught up.

## Why every net missed it

- **The fallbacks hid the bug.** Both 30 s paths are designed as recovery
  for a missed wake, so a missed wake turned into a delay instead of a
  failure. River's own code comment says the poll covers limited
  notifications, and the continuation wake was written for snoozes only.
  Nobody checked inserts against the limiter.
- **Waits were sized for the worst case.** The blackbox harness waits one
  to three minutes for convergence, which absorbs one or more 30 s stalls.
  No test asserted how soon work starts.
- **The startup fetch masked the bug in unit tests.** River's first fetch
  after start, and its trailing debounced fetch, pick up jobs inserted in
  the first ~100 ms. A queue test that inserts right after start passes
  without the fix. The new test waits out that window first.
- **A slow suite was accepted as normal.** `server/app` took 454 s and was
  treated as heavy integration work. Its time was mostly idle waiting,
  which a CPU profile would not show; goroutine dumps and timestamped
  traces did.

## Guardrails added

All in [`server/internal/ingest/queue`](../../server/internal/ingest/queue/doc.go),
run by the existing `server:test` task:

- [`TestJobInsertedInsideTheNotificationCooldownStartsWithoutThePoll`](../../server/internal/ingest/queue/continuation_wake_test.go)
  inserts a second job while the first runs, and requires it to start
  within 3 s. It fails without the driver's committed-insert wake
  (`continuationTx`).
- [`TestFinishingAJobRunsJobsSettledAfterTheCommit`](../../server/internal/ingest/queue/continuation_wake_test.go)
  requires the `jobsSettled` hook that [`queue.New`](../../server/internal/ingest/queue/queue_setup.go)
  takes to run after a finished job's state is committed. The Server
  passes the catalog scheduler's wake, so a skipped duplicate is derived
  again at once.
- [`TestSchedulerRunsADeferredScanWhenItFallsDue`](../../server/internal/ingest/queue/scheduler_test.go)
  queues a scan with `not_before` 500 ms ahead and a one-minute interval.
  It requires the scan to start after `not_before` and within 5 s. It
  fails without `Scheduler.nextPassDelay`.

The [background-work view](../../docs/atlas/views/dataflow/background-work.yaml)
now shows the job-finished wake.
