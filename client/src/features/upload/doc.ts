/**
 * # Upload
 *
 * Upload owns getting files into a Repository: the dialog, drops anywhere in
 * the signed-in app, the upload jobs of the session, the transfer (whole or
 * chunked) and the tray that shows the jobs.
 *
 * ## State
 *
 * {@link jobs} holds every job of the session, added by {@link startUpload}
 * (the dialog, a drop) and run one after another; {@link jobsReducer} is the
 * job boundary. Each {@link UploadJob} has its files, a phase (queued,
 * running, paused, stopping, finished, blocked), a {@link JobSummary} counted
 * from per-file progress and a {@link TransferMeter}. The progress of the job
 * being sent stays outside the signal and is sampled into it at most four
 * times a second. {@link pauseJob}, {@link resumeJob} and {@link stopJob} act
 * on the job's {@link UploadControl}; {@link retryJob} sends a finished job's
 * failed files, or a blocked job's, again in its place. The web host keeps a
 * job's files until nothing can send them again. Nothing is persisted.
 * {@link libraryVersion} tells walls that the set of assets changed.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   UploadDialog --> startUpload
 *   listenForDrops --> startUpload
 *   startUpload --> jobsReducer
 *   jobsReducer --> runUpload
 *   runUpload --> jobsReducer
 *   jobsReducer --> UploadTray
 *   UploadTray --> pauseJob
 *   UploadTray --> retryJob
 *   retryJob --> startUpload
 * ```
 *
 * A drop goes to the Repository used last; one the Server will not take, or
 * a Server that does not answer, keeps the job as blocked, and the tray says
 * why with Retry. A drop while a job is being sent waits in the queue. Files
 * the system opens the desktop app with ({@link offerUpload}) are staged in
 * the dialog, which asks for the Repository.
 *
 * {@link UploadTray} is a card per job at the bottom right. Sending, a card is
 * one line (percent, bar, Pause or Resume, Stop) or its details: one graph
 * that is both the progress bar and the speed record (an `nsh/base/plot`
 * Area and Line, the speed now on a hairline), the file being sent, a rounded
 * time left, and what remains. Text and graph change at most twice a second.
 *
 * ## Data
 *
 * {@link runUpload} hashes each file, posts small ones in batches and larger
 * ones (above {@link CHUNK_THRESHOLD}) in chunks, then follows each receipt
 * until it is listed. Every multipart request takes one of the Server's
 * in-flight slots and first passes the pause gate ({@link acquireSlot}):
 * Pause holds each request not yet sent (a large file between its chunks)
 * while those in flight finish, Resume lets them go on, and Stop aborts the
 * ones in flight.
 *
 * The meter is client-side only: {@link recordSample} takes the samples,
 * {@link estimateTimeLeft} rounds the remaining time into bands once there
 * are enough of them, and {@link buildGraph} turns the 240 buckets into the
 * plot's rows and scales.
 *
 * @module
 */
import type { UploadDialog } from "./UploadDialog";
import type { UploadTray } from "./UploadTray";
import type { acquireSlot, UploadControl } from "./model/control";
import type { buildGraph } from "./model/graph";
import type { JobSummary } from "./model/job-summary";
import type { jobsReducer, UploadJob } from "./model/jobs";
import type { estimateTimeLeft, recordSample, TransferMeter } from "./model/transfer-meter";
import type { CHUNK_THRESHOLD, libraryVersion, runUpload } from "./process";
import type { jobs, listenForDrops, offerUpload, pauseJob, resumeJob, retryJob, startUpload, stopJob } from "./state";

export {};
