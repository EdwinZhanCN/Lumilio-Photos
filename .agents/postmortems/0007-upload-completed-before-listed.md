# Postmortem 0007: An upload read as completed before the library listed it

## Executive summary

Since the browse wall lists a media item only once its primary asset's
metadata has been read (#308, decision
[2026-12-01-assets-arrive-once-read](../decisions/2026-12-01-assets-arrive-once-read.md)),
an upload's status said `completed` up to a few hundred milliseconds before
browse could find the file. The ingest job completes the ingest receipt as
soon as it has made the Asset; the first analyze is a separate job that runs
after it. A client that waited for `completed` and then listed the library
missed its file: the Web upload dialog resets the library lists the moment
uploads complete, and the `@people` E2E failed its first attempt in three
of four runs with "ingested … is missing from the browse API". The status
read now reports a completed receipt as `pending` until the media item
holding the Asset is listable. The change reached `dev` only.

## What broke

- `pipelineRuntime.ingest` runs `AssetProcessor.IngestAsset` (Asset, media
  item, requested pipeline stages) and then `Coordinator.ApplyIngestReceipt`,
  which sets the receipt `completed`.
- `media_item_browse_facts.listable` requires the primary asset's analyze
  stage to have applied once, stopped, or failed once. The catalog scheduler
  hands that analyze to River after the receipt commit.
- `upload.Service.OperationStatuses` returned the receipt state as is. On the
  E2E stack every one of 48 People uploads had its first analyze applied
  116–280 ms after its receipt completed (receipt and pipeline-state
  `updated_at` in a copy of the stack's catalog).

## Why every net missed it

- **The receipt was not the listing.** #308 changed what "visible" means but
  left the one status a client waits on tied to ingest. No test put the
  receipt next to the browse query.
- **Go black-box tests poll browse.** `server/app` acceptance tests wait for
  a filename with `waitFor` after the receipt is terminal, so the gap was
  absorbed by design rather than detected.
- **The E2E retry hid it.** The People spec looked up each Asset once, but
  Playwright retried the test and the retry usually passed, so the run read
  as flaky rather than failing.

## Guardrails added

In [`server/internal/ingest/upload`](../../server/internal/ingest/upload/doc.go),
run by the existing `server:test` task:

- [`TestOperationStatusIsCompletedOnlyOnceBrowseListsTheUpload`](../../server/internal/ingest/upload/operation_status_test.go)
  puts each upload in the catalog state ingest leaves behind and requires
  its status and the unified browse count to agree: `pending` with no
  browse row until the first analyze applies, fails once, or stops; then
  `completed` with the row. It fails on the old status read.
