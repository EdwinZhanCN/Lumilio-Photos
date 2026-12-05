# Monitor

Monitor owns the admin-only operational pages: Processing at
`/settings/processing` and Lumen Intelligence at `/lumen`, which has its
own sidebar entry because it is a view of the collection, not a setting
(its capability switches live in Settings → AI). It
observes and triggers backend work but does not define task enablement,
queue semantics, or repository configuration. The route table gates both
routes by role, so no page draws its own "admin only" card.

## State

[ProcessingPage](./flows/processing/ProcessingPage.tsx) holds only the open state of Diagnostics and of one
failed file's Details dialog ([FailedStage](./flows/processing/FailedStage.tsx)). Everything else is
TanStack Query server state: the processing snapshot, a failing stage's
failed files (a bounded page, grown by Show more), and the diagnostics read,
which runs only while its dialog is open. [LumenIntelligenceView](./flows/lumen/LumenIntelligenceView.tsx)
holds the map's selection, search text, and chosen subject; none of it is
persisted.

## Flows

```mermaid
flowchart TD
    ROUTE["/settings/processing"] --> PAGE["ProcessingPage (status Ledger)"]
    PAGE --> SENTENCE["status sentence"]
    PAGE --> ATTENTION["attention group: FailedStage rows"]
    PAGE --> PIPELINE["PipelineTable"]
    PAGE --> DIAG["DiagnosticsDialog + QueueList"]
    ATTENTION --> RETRY["retry stage / retry file"]
    ATTENTION --> DETAILS["FailureDetails"]
```

[ProcessingPage](./flows/processing/ProcessingPage.tsx) is a status Ledger. It opens with one sentence made
by [processingSentence](./model/processingStatus.ts) from the snapshot's overview: "Everything is
processed.", "12 files are waiting.", or "1 file needs attention and 12 are
waiting." Files are the overview's distinct media counts, never a sum over
stages (one file passes through several); Catalog updates are counted apart
as updates. Work already running reads "in progress" rather than "waiting".
A caption says when the snapshot was generated, and a failed refresh keeps
the last numbers under a warning.

The attention group exists only while a stage has failures. For each
failing stage, [FailedStage](./flows/processing/FailedStage.tsx) lists one row for the stage (how many
failed, with whole-stage Retry all where the Server accepts it) and one row
per failed file with its reason in plain words, Retry (for stages that
reprocess a single file), and Details. If the files cannot be listed, the
stage row alone still says how many failed and offers the stage retry.
[FailureDetails](./flows/processing/FailureDetails.tsx) shows the stage, reason, attempts, and last attempt
the Server records; it has no raw error text to show.

[PipelineTable](./flows/processing/PipelineTable.tsx) follows: one row per stage with waiting, running, and
failed as tabular numbers (zeros muted), a state badge only for a stage that
is failing or retrying, and the stage's last activity. Diagnostics is a
header action. [DiagnosticsDialog](./flows/processing/DiagnosticsDialog.tsx) holds River delivery totals and,
through [QueueList](./flows/processing/QueueList.tsx), each queue's remaining work, errors, and latest
activity, with error samples folded below; they are labelled as delivery
attempts, not file progress.

The tray animation, overview tiles, grid charts, and orbit of the earlier
Monitor are retired. Indexing coverage and the Lumi nodes belong to Lumen
Intelligence.

`useProcessingSummary` from the public entry ([useProcessingStatusLine](./api/useProcessingStatus.ts)) gives the app shell's
sidebar status line one state (idle, busy, attention, or unknown) with the
waiting and failed counts. It shares the snapshot query, so it adds no
polling, and it returns unknown without a request for non-administrators.

Lumen Intelligence (`/lumen`) is a black Workbench: the map of
meaning. [LumenIntelligenceView](./flows/lumen/LumenIntelligenceView.tsx) draws a Canvas 2D map engine behind
a renderer seam, fed by [useLumenMap](./api/useLumenMap.ts), beside a docked panel of real
coverage and nodes from [useLumenFacts](./api/useLumenFacts.ts). Its status sentence at the
foot is true in every state: reading, all understood, no node connected.
Until the Server serves positions, regions, colours, thumbnail atlases,
neighbours, and an arrival feed, [useLumenMap](./api/useLumenMap.ts) reports the map as
unavailable: the canvas stays black under the sentence and no position is
invented. The engine is exercised without the Server by a deterministic
fixture used by tests and by the DEV-only `?preview=fixture`.

Storage administration is not a Monitor tab. Storage Locations,
Repositories, capacity, verification, and the lifecycle audit belong to the
admin Storage route owned by `features/repositories`; Monitor reports
processing health only. Keeping storage out of Monitor leaves exactly one
authority for a storage fact.

## Data

[useProcessingSummary](./api/useProcessing.ts) polls `/api/v1/admin/processing` every five
seconds. Every stage has the same fields — remaining, queued, running,
retrying, failed, and done for per-file stages — computed from Catalog
desired/applied facts; River supplies only running and retryable
deliveries. Reindex work is attributed as a source of Analysis, never a
stage. [useProcessingStageItems](./api/useProcessing.ts) pages a stage's failed or waiting
subjects with public reason codes; [useRetryProcessingStage](./api/useProcessing.ts) and
[useRetryProcessingItem](./api/useProcessing.ts) re-request failures through the Catalog.
[useProcessingDiagnostics](./api/useProcessing.ts) reads delivery diagnostics only while the
dialog is open.
[useCapabilities](../../lib/capabilities/useCapabilities.ts) and [useLumenRuntime](./api/useLumenRuntime.ts) poll every five seconds.
The public capability snapshot supplies de-sensitized task availability;
the administrator runtime snapshot supplies typed discovery-backend,
transport, compatibility, and node diagnostics. Refresh observes both
snapshots and never restarts or rescans discovery.

[useAssetIndexingStats](./api/useAssetIndexing.ts) polls repository-aware coverage every fifteen
seconds. [AssetIndexingStats](./api/useAssetIndexing.ts) distinguishes photo and video totals and
semantic, video-semantic, BioCLIP, OCR, and face coverage.
[useRebuildAssetIndexes](./api/useAssetIndexing.ts) can enqueue semantic, video-semantic, OCR, or
face work; BioCLIP is visible here but its album-scoped rebuild belongs to
Collections. [extractRebuildResponseData](./api/useAssetIndexing.ts) interprets accepted/disabled
task results without inventing response shapes.
