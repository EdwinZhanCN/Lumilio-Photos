/**
 * # Monitor
 *
 * Monitor owns what the Server is processing: the Processing page, the
 * sidebar's status line, and Lumi Intelligence (`/lumen`, admins).
 *
 * ## State
 *
 * {@link processingState} is polled every 5 s for an administrator
 * ({@link pollProcessing}). While open, the page, each failing stage's files
 * and the Diagnostics dialog read again every 5 s ({@link poll}, web/'s
 * `refetchInterval`), and Refresh reads at once. So do all of them when the
 * computer wakes or its network comes back.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   ProcessingPage --> FailedStage
 *   ProcessingPage --> DiagnosticsDialog
 *   pollProcessing --> processingState
 *   LumenPage --> lumenStatus
 * ```
 *
 * ## Data
 *
 * `/admin/processing` gives the facts ({@link processingFacts},
 * {@link processingSentence}); a stage's failed items, retries and
 * `/admin/processing/diagnostics` serve {@link FailedStage} and
 * {@link DiagnosticsDialog}, whose copied text is {@link buildDiagnosticText}.
 * Lumi Intelligence reads coverage per capability ({@link loadCoverage},
 * `/assets/indexing/stats`) and the nodes ({@link loadNodes},
 * `/admin/lumen/runtime`), and {@link lumenStatus} picks the foot's sentence.
 * The Server serves no map layers yet, so the map says it is not available.
 *
 * @module
 */
import type { DiagnosticsDialog } from "./DiagnosticsDialog";
import type { FailedStage } from "./FailedStage";
import type { ProcessingPage } from "./ProcessingPage";
import type { poll } from "./poll";
import type { processingFacts, processingSentence } from "./processing";
import type { buildDiagnosticText } from "./queues";
import type { pollProcessing, processingState } from "./statusLine";
import type { LumenPage } from "./lumen/LumenPage";
import type { loadCoverage, loadNodes } from "./lumen/facts";
import type { lumenStatus } from "./lumen/lumenStatus";

export {};
