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
 *   LumenPage --> MeaningMap
 *   LumenPage --> AssetPanel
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
 *
 * The map of meaning ({@link readMeaningMap}, `/lumen/map`) is read whole once
 * for each revision the Server computes; every 5 s the assets that joined it
 * since, and every 15 s those Lumi has still to read. {@link MeaningMap} draws
 * it: {@link Points} holds the assets in columns, and a drawing is made when
 * the camera comes to rest or leaves what is drawn, not for every frame.
 * Small pictures are drawn from {@link Sheets}, 64 assets to one image
 * (`/assets/thumbnail-sheet`); larger ones are the assets' own thumbnails.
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
import type { AssetPanel } from "./lumen/map/AssetPanel";
import type { readMeaningMap } from "./lumen/map/data";
import type { MeaningMap } from "./lumen/map/MeaningMap";
import type { Points } from "./lumen/map/scene";
import type { Sheets } from "./lumen/map/sheets";

export {};
