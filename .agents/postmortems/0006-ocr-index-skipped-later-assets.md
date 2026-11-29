# Postmortem 0006: OCR text search missed text recognized after the first pass

## Executive summary

Since the catalog scheduler took over OCR index scheduling (#189, shipped in
`v26.1.0-beta.1` and `v26.1.0-beta.2`), text that OCR Text Recognition found in
a photo could stay out of search. The scheduler numbered OCR index passes
with the largest `ocr_index_outbox.revision`. That revision counts per Asset:
every Asset's first OCR save is revision 1. Once a pass had completed at
version 1, another Asset's first save did not raise the maximum, so no new
pass started. Its outbox row stayed queued until some Asset's text was
recognized more times than any before. Nothing was lost; the SQLite rows and
the outbox stayed correct, and a full rebuild indexed everything. The pass
number is now the pipeline state's own counter, and a regression test runs
two Assets through the scheduler and the projection apply.

## What broke

- `Scheduler.ensureOCRState` set `source_revision` and `projection_version`
  to `MAX(revision)` over the outbox, and the scheduler derived a delivery
  only while `applied_revision < projection_version`.
- `revision` is per Asset (`enqueueOCRIndexOutbox` bumps the Asset's own
  row). Two Assets saved one after the other each have revision 1, so after
  the first pass applied version 1, the second Asset's row never looked
  newer than what had been applied.
- In a library recognized photo by photo, the first photo or the first batch
  indexed, and later photos waited, often indefinitely.

## Why every net missed it

- **No test crossed the scheduler and the apply.** No test called
  `Coordinator.ApplyOCRProjection` at all, and the OCR service tests asserted
  only that a save notified `bleveocr.OutboxTrigger`. Nothing ran a second
  Asset's save after a completed pass and asked the index for it.
- **The wake hint looked like coverage.** `OutboxTrigger.Notify` recorded a
  pending wake that no production code read, while the tests asserting it
  still passed. It is deleted.
- **E2E seeds disable OCR.** The general Playwright seed turns OCR workers
  off, so no browser test recognized two photos and searched for both.
- **Revision names hid the units.** The outbox's `revision` and the pipeline
  state's `projection_version` are both called revisions, so treating one as
  the other read as natural.

## Guardrails added

In [`server/internal/ingest/queue`](../../server/internal/ingest/queue/doc.go),
run by the existing `server:test` task:

- [`TestSchedulerIndexesTheOCRSavedAfterAnotherAssetsPassCompleted`](../../server/internal/ingest/queue/scheduler_ocr_test.go)
  saves OCR text for two Assets one after the other, runs each scheduler
  pass through the Bleve publish and `Coordinator.ApplyOCRProjection`, and
  requires both texts to be searchable and the outbox empty. It fails on the
  old `ensureOCRState`.
- [`TestOCRDeliveryOfAnOlderPassIsStaleAndKeepsItsRows`](../../server/internal/ingest/queue/scheduler_ocr_test.go)
  requires a running pass to be left alone and a late delivery of a
  completed pass to apply as stale while its rows stay queued. It fails both
  on the old code and on a fix that restarts a running pass.
