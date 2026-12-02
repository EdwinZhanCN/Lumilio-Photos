# Upload

Upload owns browser file intake, the upload jobs of the session, hashing,
duplicate precheck, batch and chunk transport, ingest-job tracking, and the
progress tray. It is not a page: dropping files anywhere starts at once,
[UploadButton](./flows/dialog/UploadButton.tsx) opens a dialog for choosing deliberately, and progress
lives in a tray that survives navigation.

## State

[UploadProvider](./state/UploadProvider.tsx) wraps the application with [UploadContext](./state/context.ts) and
hosts the single [UploadDialog](./flows/dialog/UploadDialog.tsx). [jobsReducer](./state/jobs.ts) is the job
boundary: each [UploadJob](./state/jobs.ts) holds its files, a phase, a
[JobSummary](./model/job-summary.ts) counted from per-file progress, and a
[TransferMeter](./model/transfer-meter.ts). Jobs run one after another through
[useUploadProcess](./modules/process/useUploadProcess.tsx); every job, running or finished, stays until the
person closes it. Nothing is persisted, so progress remains visible across
routes without pretending interrupted browser work is resumable after a
reload.

## Flows

```mermaid
flowchart LR
    DROP["UploadDropTarget"] --> START["start a job"]
    DIALOG["UploadDialog"] --> START
    START --> JOBS["jobsReducer"]
    JOBS --> PROCESS["useUploadProcess"]
    PROCESS --> HASH["useGenerateHashcode"]
    HASH --> PRECHECK["precheckUploads"]
    PRECHECK --> TRANSPORT["Batch or chunk transport"]
    TRANSPORT --> WAIT["waitForUploadOperations"]
    JOBS --> TRAY["UploadTray"]
```

[useUploadProcess](./modules/process/useUploadProcess.tsx) fingerprints each file with
[useGenerateHashcode](./modules/process/useGenerateHashcode.ts), asks [precheckUploads](../../lib/upload/uploadTransport.ts) which ones the
Repository already holds, sends the rest, and follows each ingest receipt
through [waitForUploadOperations](../../lib/upload/uploadLifecycle.ts) until it is terminal.

[UploadDropTarget](./flows/drop/UploadDropTarget.tsx) listens on the window: a drop starts a job to the
Repository used last, with no confirmation, and a quiet outline shows only
while files are dragged over. [UploadDialog](./flows/dialog/UploadDialog.tsx) chooses the Repository
through [useWorkingRepository](../repositories/index.ts) and the files or folders on purpose,
explains a blocked target inside the dialog, and holds the supported formats
behind a disclosure. A target the Server will not admit, or being offline,
keeps the job as blocked so the tray's attention row says why.

[UploadTray](./flows/tray/UploadTray.tsx) is fixed at the bottom right above the player bar. Its
collapsed view is one line with percent, bar, Pause, and Stop. Its detailed
view is one graph that is both progress bar and speed record, with the file
being sent, a rounded time left, and what remains. Pause stops new files from
starting while transfers already under way finish; Stop also aborts batch
requests in flight. A chunked transfer cannot be aborted mid-file yet, so a
stopping job waits for it. Text and graph change at most twice a second.

## Data

The meter is client-side only. [recordSample](./model/transfer-meter.ts) takes at most four
samples a second, [smoothRate](./model/transfer-meter.ts) averages them, [mergeSample](./model/transfer-meter.ts)
files them into 240 buckets by progress fraction, and [estimateTimeLeft](./model/transfer-meter.ts)
rounds the remaining time into bands and stays hidden until it has enough
samples. [buildGraph](./model/graph.ts) draws the buckets as an SVG area with no chart
dependency and no animation loop; it redraws only when a sample arrives. The
browser makes no thumbnails.

The browser fingerprint mirrors backend BLAKE3 policy: full content through
100 MiB, then a quick hash over little-endian size plus fixed first and last
chunks. Small files use [useBatchUploadMutation](./api/useUploadMutations.ts), large files use
[useChunkedUploadMutation](./api/useUploadMutations.ts), and [useUploadConfig](./api/useUploadQueries.ts) reads the
server-owned chunk and concurrency limits. Size accompanies the hash during duplicate checks. Per-file success,
duplicate, transport failure, and ingest failure remain distinct so retryable
`File` objects stay with the job and Retry sends only them. Shared Problem
values are localized by [useUploadProcess](./modules/process/useUploadProcess.tsx) at the queue boundary.
