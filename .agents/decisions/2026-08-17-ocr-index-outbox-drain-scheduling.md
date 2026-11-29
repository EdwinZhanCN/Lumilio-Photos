# Decision: Wake OCR index drains from committed mutations

Status: implemented

## Problem

OCR search correctly treats SQLite rows and its revision outbox as
authoritative, but the queue inserted and executed a River outbox-drain job
every second even when the outbox was empty. A continuously running idle
instance therefore produced roughly 86,400 no-op jobs per day, added SQLite
queue churn, and made Monitor look as if the Bleve index were constantly being
rebuilt. The planned transcript sidecar was also positioned to copy this
scheduling pattern.

## Decision

Committed OCR result changes and asset Trash/restore changes send a
best-effort process-local notification to the OCR outbox trigger. Notifications
within a tick coalesce into one pending wake. The one-second River periodic
constructor remains only as an in-memory debounce check: it returns no job
while idle and inserts a drain job after a notification.

The revisioned SQLite outbox remains the durable recovery boundary. The
trigger schedules an unconditional drain at startup and once per minute so a
commit followed by a process crash, a missed notification, or a failed job
insertion cannot strand index work indefinitely. The drain job retains
one-second period uniqueness so a mutation arriving while an earlier drain is
running can create a later follower without duplicate jobs inside one tick.

## Alternatives considered

**Keep the unconditional one-second River job** — rejected because it turns an
idle consistency check into persistent queue and SQLite write load, and makes
operational activity misleading.

**Only increase the fixed polling interval** — rejected as the final design.
It reduces churn but couples normal search freshness to the recovery interval
and continues creating empty jobs forever.

**Insert one River job transactionally for every outbox mutation** — rejected
because the outbox already coalesces work and large OCR imports would create a
second per-asset job stream whose trailing jobs mostly drain nothing.

**Use only process-local notifications** — rejected because a notification is
intentionally not durable. The startup and one-minute recovery drain are the
required complement to the SQLite outbox.

## Note 2026-11-29: scheduler-derived passes replace the trigger

The River periodic drain and `bleveocr.OutboxTrigger` were superseded when
the catalog scheduler took over OCR index scheduling (#189): it wakes on
every committed catalog write and derives an OCR delivery from
`ocr_projection_pipeline_state`, so no OCR-specific wake exists. The
trigger's `Notify` had no reader left; it and the `OCRIndexNotifier` seam
are deleted.

The scheduler had numbered passes with `MAX(ocr_index_outbox.revision)`.
That revision counts per Asset, so after one pass completed, another Asset's
first save (revision 1) started no pass and stayed out of search
([postmortem 0006](../postmortems/0006-ocr-index-skipped-later-assets.md)).
Now the pass number is the pipeline state's own counter.
`Scheduler.ensureOCRState` bumps `source_revision` and `projection_version`
to `projection_version + 1` whenever the outbox holds rows and the last pass
has completed (`applied_revision >= projection_version`). It leaves a running
pass alone, so a steady stream of saves cannot keep its batches stale. A
late delivery of an older pass is stale in `Coordinator.ApplyOCRProjection`
before it acknowledges a row, so its rows stay queued for the new pass. The
SQLite outbox remains the durable recovery boundary.
