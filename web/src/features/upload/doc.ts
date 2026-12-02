/**
 * # Upload
 *
 * Upload owns browser file intake, the upload jobs of the session, hashing,
 * duplicate precheck, batch and chunk transport, ingest-job tracking, and the
 * progress tray. It is not a page: dropping files anywhere starts at once,
 * {@link UploadButton} opens a dialog for choosing deliberately, and progress
 * lives in a tray that survives navigation.
 *
 * ## State
 *
 * {@link UploadProvider} wraps the application with {@link UploadContext} and
 * hosts the single {@link UploadDialog}. {@link jobsReducer} is the job
 * boundary: each {@link UploadJob} holds its files, a phase, a
 * {@link JobSummary} counted from per-file progress, and a
 * {@link TransferMeter}. Jobs run one after another through
 * {@link useUploadProcess}; every job, running or finished, stays until the
 * person closes it. Nothing is persisted, so progress remains visible across
 * routes without pretending interrupted browser work is resumable after a
 * reload.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *     DROP["UploadDropTarget"] --> START["start a job"]
 *     DIALOG["UploadDialog"] --> START
 *     START --> JOBS["jobsReducer"]
 *     JOBS --> PROCESS["useUploadProcess"]
 *     PROCESS --> HASH["useGenerateHashcode"]
 *     HASH --> PRECHECK["precheckUploads"]
 *     PRECHECK --> TRANSPORT["Batch or chunk transport"]
 *     TRANSPORT --> WAIT["waitForUploadOperations"]
 *     JOBS --> TRAY["UploadTray"]
 * ```
 *
 * {@link useUploadProcess} fingerprints each file with
 * {@link useGenerateHashcode}, asks {@link precheckUploads} which ones the
 * Repository already holds, sends the rest, and follows each ingest receipt
 * through {@link waitForUploadOperations} until it is terminal.
 *
 * {@link UploadDropTarget} listens on the window: a drop starts a job to the
 * Repository used last, with no confirmation, and a quiet outline shows only
 * while files are dragged over. {@link UploadDialog} chooses the Repository
 * through {@link useWorkingRepository} and the files or folders on purpose,
 * explains a blocked target inside the dialog, and holds the supported formats
 * behind a disclosure. A target the Server will not admit, or being offline,
 * keeps the job as blocked so the tray's attention row says why.
 *
 * {@link UploadTray} is fixed at the bottom right above the player bar. Its
 * collapsed view is one line with percent, bar, Pause, and Stop. Its detailed
 * view is one graph that is both progress bar and speed record, with the file
 * being sent, a rounded time left, and what remains. Pause stops new files from
 * starting while transfers already under way finish; Stop also aborts batch
 * requests in flight. A chunked transfer cannot be aborted mid-file yet, so a
 * stopping job waits for it. Text and graph change at most twice a second.
 *
 * ## Data
 *
 * The meter is client-side only. {@link recordSample} takes at most four
 * samples a second, {@link smoothRate} averages them, {@link mergeSample}
 * files them into 240 buckets by progress fraction, and {@link estimateTimeLeft}
 * rounds the remaining time into bands and stays hidden until it has enough
 * samples. {@link buildGraph} draws the buckets as an SVG area with no chart
 * dependency and no animation loop; it redraws only when a sample arrives. The
 * browser makes no thumbnails.
 *
 * The browser fingerprint mirrors backend BLAKE3 policy: full content through
 * 100 MiB, then a quick hash over little-endian size plus fixed first and last
 * chunks. Small files use {@link useBatchUploadMutation}, large files use
 * {@link useChunkedUploadMutation}, and {@link useUploadConfig} reads the
 * server-owned chunk and concurrency limits. Size accompanies the hash during duplicate checks. Per-file success,
 * duplicate, transport failure, and ingest failure remain distinct so retryable
 * `File` objects stay with the job and Retry sends only them. Shared Problem
 * values are localized by {@link useUploadProcess} at the queue boundary.
 *
 * @module
 */
import type { useBatchUploadMutation, useChunkedUploadMutation } from "./api/useUploadMutations.ts";
import type { useUploadConfig } from "./api/useUploadQueries.ts";
import type UploadButton from "./flows/dialog/UploadButton.tsx";
import type UploadDialog from "./flows/dialog/UploadDialog.tsx";
import type UploadDropTarget from "./flows/drop/UploadDropTarget.tsx";
import type UploadTray from "./flows/tray/UploadTray.tsx";
import type { buildGraph } from "./model/graph.ts";
import type { JobSummary } from "./model/job-summary.ts";
import type {
  TransferMeter,
  estimateTimeLeft,
  mergeSample,
  recordSample,
  smoothRate,
} from "./model/transfer-meter.ts";
import type { useGenerateHashcode } from "./modules/process/useGenerateHashcode.ts";
import type { useUploadProcess } from "./modules/process/useUploadProcess.tsx";
import type { UploadContext } from "./state/context.ts";
import type { UploadJob, jobsReducer } from "./state/jobs.ts";
import type { UploadProvider } from "./state/UploadProvider.tsx";
import type { useWorkingRepository } from "../repositories/index.ts";
import type { waitForUploadOperations } from "../../lib/upload/uploadLifecycle.ts";
import type { precheckUploads } from "../../lib/upload/uploadTransport.ts";
