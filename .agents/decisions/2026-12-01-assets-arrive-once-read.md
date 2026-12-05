# Decision: An asset joins the wall once its metadata is read

Status: implemented 2026-12-01. It reads the Arriving row of
[DESIGN.md](../../docs/DESIGN.md) ("A new asset appears in the wall as soon
as the Server knows it") as "as soon as the Server has read it".

## Problem

After an upload of a few hundred photographs the wall showed every new asset
under Today, and each tile turned into a warning mark a few seconds later.

- An asset was listed as soon as ingest created its row. Its capture time was
  then the file's modification time, which for an upload is the moment the
  Server wrote the file; the real capture time arrived only with the analyze
  stage, and the wall never moved the asset there until it was fetched again.
- A tile retried a missing thumbnail three times (1, 2 and 4 s) and then
  marked the asset as failed. Thumbnails of a large upload take minutes, so
  every waiting asset was marked, and stayed marked after its thumbnail
  existed.
- The product state that tells "still processing" from "failed"
  (`assets.status`) reached the browser as base64 bytes and was never read.

## Decision

- **Listed once read.** The browse view `media_item_browse_facts` carries
  `listable`: the primary asset's analyze stage has applied at least once
  (`applied_version > 0`), has stopped with a terminal error, or has failed
  at least once (a row in `asset_pipeline_failures`). Every unified browse
  query (expanded and collapsed lists, their counts, the file count, the
  reference list) filters active items on it, so list, totals, and
  pagination agree. Trashed and missing items are not filtered: the
  pipeline reads only active assets, so a trashed file a catalog rebuild
  finds would otherwise never reach the Trash.
  An asset arrives at its own capture date, with RAW+JPEG pairing already
  applied. Thumbnails still arrive afterwards, as the Arriving row draws.
- **Only the first read is waited for.** A failed first read lists the asset
  at once, at its upload time and still processing; a later successful retry
  moves it to its capture date. A failure backs off for about seven and a
  half minutes before it is terminal, and hiding an upload for that long
  because ExifTool is missing or failing would be worse than showing it at
  the wrong date. All three facts only grow (`applied_version` never falls,
  a failure row is never deleted), so neither a reprocess nor a retry hides
  an item already shown.
- **First analyzes first.** The catalog scheduler derives first analyzes
  (`stage = 'analyze' AND applied_version = 0`) ahead of every other pending
  stage, so they enter River first and run first within their QoS class. A
  large upload or a first scan fills the wall at the pace of metadata reads,
  and thumbnails follow. Re-analyzes keep their place in time.
- **An upload completes once listed.** The status of an upload
  (`GET /api/v1/assets/batch/operations` and its stream) reads a completed
  ingest receipt as `pending` until the media item holding the Asset is
  listable, so a client that waits for `completed` and then lists the
  library finds the file. The receipt itself still completes at ingest: it
  is the ingest work record the scheduler and the processing summary read.
  ([postmortem 0007](../postmortems/0007-upload-completed-before-listed.md))
- **A typed status.** `dto.AssetDTO.status` is `dto.AssetStatusDTO`
  (`{state: processing | completed | failed}`); an unreadable stored value
  reads as processing.
- **A tile waits for an arriving picture.** `MediaThumbnail` keeps retrying
  the thumbnail of a processing asset, with pauses growing to 10 s, while the
  tile is on screen, and never marks it; any other asset keeps the three
  retries and the warning mark.

## Alternatives considered

**Gate the wall on thumbnails (analyze and derivatives both done)** —
rejected. It contradicts the Arriving row: progress is the person's pictures
arriving as soft fields that come up into pictures, and it would also hide
an asset whose only problem is a slow thumbnail.

**Filter tiles without a thumbnail in the browser** — rejected. The browser
cannot know a thumbnail exists without requesting it, the paginated list
would come back with holes, and every Server-computed number (totals, group
counts, the time ruler) would disagree with what is drawn.

**Send the browser's `File.lastModified` with an upload as the provisional
capture time** (what Immich does) — rejected. It is the time the file was
last written on the person's computer, which after an export, AirDrop, or a
download is today; the asset would still jump when EXIF arrived. It also
only reaches uploads, not scans.

**Read the capture date (or all of analyze) during ingest** — rejected. A
date-only read runs ExifTool twice per file; moving analyze into ingest
needs the metadata computation to work before the asset row exists and
leaves the repository-wide stack detection with no good home inside an
ingest transaction. Gating on analyze gets the same first appearance with
no change to either stage.

**Promote first analyzes to Interactive QoS** — rejected. A first scan of a
large library would then queue tens of thousands of interactive jobs ahead
of the uploads' ingest, which is the work that is interactive.

## Known limits

- The wall does not refetch while the person watches it; a new asset
  appears on the next fetch of the list (mount, window focus, reconnect).
  Live arrival is part of the Arriving row and is not built yet.
