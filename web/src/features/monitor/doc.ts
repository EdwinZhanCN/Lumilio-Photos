/**
 * # Monitor
 *
 * Monitor owns the admin-only operational pages: Processing at
 * `/settings/processing` and Lumen Intelligence at `/settings/lumen`. It
 * observes and triggers backend work but does not define task enablement,
 * queue semantics, or repository configuration. The route table gates both
 * routes by role, so no page draws its own "admin only" card.
 *
 * ## State
 *
 * {@link ProcessingPage} holds only the open state of Diagnostics and of one
 * failed file's Details dialog ({@link FailedStage}). Everything else is
 * TanStack Query server state: the processing snapshot, a failing stage's
 * failed files (a bounded page, grown by Show more), and the diagnostics read,
 * which runs only while its dialog is open. The ML view's optional repository
 * scope is local to {@link MonitorOverview} and is not persisted as browse or
 * upload preference.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart TD
 *     ROUTE["/settings/processing"] --> PAGE["ProcessingPage (status Ledger)"]
 *     PAGE --> SENTENCE["status sentence"]
 *     PAGE --> ATTENTION["attention group: FailedStage rows"]
 *     PAGE --> PIPELINE["PipelineTable"]
 *     PAGE --> DIAG["DiagnosticsDialog + QueueList"]
 *     ATTENTION --> RETRY["retry stage / retry file"]
 *     ATTENTION --> DETAILS["FailureDetails"]
 * ```
 *
 * {@link ProcessingPage} is a status Ledger. It opens with one sentence made
 * by {@link processingSentence} from the snapshot's overview: "Everything is
 * processed.", "12 files are waiting.", or "1 file needs attention and 12 are
 * waiting." Files are the overview's distinct media counts, never a sum over
 * stages (one file passes through several); Catalog updates are counted apart
 * as updates. Work already running reads "in progress" rather than "waiting".
 * A caption says when the snapshot was generated, and a failed refresh keeps
 * the last numbers under a warning.
 *
 * The attention group exists only while a stage has failures. For each
 * failing stage, {@link FailedStage} lists one row for the stage (how many
 * failed, with whole-stage Retry all where the Server accepts it) and one row
 * per failed file with its reason in plain words, Retry (for stages that
 * reprocess a single file), and Details. If the files cannot be listed, the
 * stage row alone still says how many failed and offers the stage retry.
 * {@link FailureDetails} shows the stage, reason, attempts, and last attempt
 * the Server records; it has no raw error text to show.
 *
 * {@link PipelineTable} follows: one row per stage with waiting, running, and
 * failed as tabular numbers (zeros muted), a state badge only for a stage that
 * is failing or retrying, and the stage's last activity. Diagnostics is a
 * header action. {@link DiagnosticsDialog} holds River delivery totals and,
 * through {@link QueueList}, each queue's remaining work, errors, and latest
 * activity, with error samples folded below; they are labelled as delivery
 * attempts, not file progress.
 *
 * The tray animation, overview tiles, grid charts, and orbit of the earlier
 * Monitor are retired. Indexing coverage and the Lumi nodes belong to Lumen
 * Intelligence.
 *
 * `useProcessingSummary` from the public entry ({@link useProcessingStatusLine}) gives the app shell's
 * sidebar status line one state (idle, busy, attention, or unknown) with the
 * waiting and failed counts. It shares the snapshot query, so it adds no
 * polling, and it returns unknown without a request for non-administrators.
 *
 * ML uses equal hundred-cell coverage fields with one shared detail region.
 * A cell is approximately one percent, not a file; no-applicable-content is
 * separate from complete coverage. The five fields collapse to three, then two
 * columns at narrow container widths.
 * {@link CapabilityOrbit} shows actual Lumi node endpoints and their advertised
 * capabilities; layout encodes no hardware, latency, or performance topology.
 * Advertisements filter nodes but do not override public capability composition.
 * Agent configuration, backend and full node diagnostics remain expandable.
 * {@link MLMonitor} combines coverage, repository options, and one confirmed
 * rebuild command. It reports no job backlog, cross-tab links, or hidden
 * legend. {@link CapabilitiesMonitor} is display-only; durable ML and agent
 * settings stay in Settings. These views are the placeholder for Lumen
 * Intelligence until it replaces them.
 *
 * Storage administration is not a Monitor tab. Storage Locations,
 * Repositories, capacity, verification, and the lifecycle audit belong to the
 * admin Storage route owned by `features/repositories`; Monitor reports
 * processing health only. Keeping storage out of Monitor leaves exactly one
 * authority for a storage fact.
 *
 * ## Data
 *
 * {@link useProcessingSummary} polls `/api/v1/admin/processing` every five
 * seconds. Every stage has the same fields — remaining, queued, running,
 * retrying, failed, and done for per-file stages — computed from Catalog
 * desired/applied facts; River supplies only running and retryable
 * deliveries. Reindex work is attributed as a source of Analysis, never a
 * stage. {@link useProcessingStageItems} pages a stage's failed or waiting
 * subjects with public reason codes; {@link useRetryProcessingStage} and
 * {@link useRetryProcessingItem} re-request failures through the Catalog.
 * {@link useProcessingDiagnostics} reads delivery diagnostics only while the
 * dialog is open.
 * {@link useCapabilities} and {@link useLumenRuntime} poll every five seconds.
 * The public capability snapshot supplies de-sensitized task availability;
 * the administrator runtime snapshot supplies typed discovery-backend,
 * transport, compatibility, and node diagnostics. Refresh observes both
 * snapshots and never restarts or rescans discovery.
 *
 * {@link useAssetIndexingStats} polls repository-aware coverage every fifteen
 * seconds. {@link AssetIndexingStats} distinguishes photo and video totals and
 * semantic, video-semantic, BioCLIP, OCR, and face coverage.
 * {@link useRebuildAssetIndexes} can enqueue semantic, video-semantic, OCR, or
 * face work; BioCLIP is visible here but its album-scoped rebuild belongs to
 * Collections. {@link extractRebuildResponseData} interprets accepted/disabled
 * task results without inventing response shapes.
 *
 * @module
 */
import type {
  AssetIndexingStats,
  extractRebuildResponseData,
  useAssetIndexingStats,
  useRebuildAssetIndexes,
} from "./api/useAssetIndexing.ts";
import type { CapabilitiesMonitor } from "./flows/overview/CapabilitiesMonitor.tsx";
import type { CapabilityOrbit } from "./flows/overview/CapabilityOrbit.tsx";
import type { MLMonitor } from "./flows/overview/MLMonitor.tsx";
import type MonitorOverview from "./flows/overview/MonitorOverview.tsx";
import type { DiagnosticsDialog } from "./flows/processing/DiagnosticsDialog.tsx";
import type { FailedStage } from "./flows/processing/FailedStage.tsx";
import type { FailureDetails } from "./flows/processing/FailureDetails.tsx";
import type ProcessingPage from "./flows/processing/ProcessingPage.tsx";
import type { PipelineTable } from "./flows/processing/PipelineTable.tsx";
import type { QueueList } from "./flows/processing/QueueList.tsx";
import type { processingSentence } from "./model/processingStatus.ts";
import type { useProcessingStatusLine } from "./api/useProcessingStatus.ts";
import type { useCapabilities } from "../../lib/capabilities/useCapabilities.ts";
import type {
  useProcessingDiagnostics,
  useProcessingStageItems,
  useProcessingSummary,
  useRetryProcessingItem,
  useRetryProcessingStage,
} from "./api/useProcessing.ts";
import type { useLumenRuntime } from "./api/useLumenRuntime.ts";
