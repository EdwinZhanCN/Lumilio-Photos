/**
 * # Repositories
 *
 * Repositories owns where originals are kept: the Storage page with its
 * Repositories and Storage Locations, adding, renaming, scanning, removing and
 * recovering them.
 *
 * ## State
 *
 * {@link buildStorageView} turns the Server's storage view into rows and
 * actions; {@link summarizeStorage} makes the status sentence and the
 * Attention group from it and the diagnostics. Dialogs keep their own drafts.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   StoragePage --> buildStorageView
 *   StoragePage --> AddRepositoryWizard
 *   StoragePage --> RecoveryDialog
 *   StoragePage --> CandidatesDialog
 *   StoragePage --> NativeTaskDialog
 *   StoragePage --> ScanHistoryDialog
 *   StoragePage --> DetailsDialog
 *   StoragePage --> summarizeStorage
 *   StoragePage --> ActivityLog
 * ```
 *
 * ## Data
 *
 * {@link loadStorageView}, {@link createRepository}, {@link renameRepository},
 * {@link scanRepository}, {@link removeRepository}, {@link loadCandidates} and
 * {@link loadRecovery}; a row's commands {@link cancelScan},
 * {@link detectStacks}, {@link detectDuplicates}, {@link rebuildLocations},
 * {@link removeRepositoryMissing} and {@link emptyRepositoryTrash}; the scans
 * {@link listScans}; the page's maintenance {@link rebuildEvents} and
 * {@link rebuildPeople}; and a location's {@link removeStorageLocation}.
 *
 * A folder outside the Default Storage Location is chosen on the computer that
 * runs the Server, by its desktop app: {@link canChooseFolders} says whether it
 * can be asked, {@link requestFolder} asks, and the answer is read with
 * {@link readTask}. What the Server finds wrong with the folder is answered
 * with {@link resolveTask}.
 *
 * @module
 */
import type { AddRepositoryWizard } from "./storage/AddRepositoryWizard";
import type { CandidatesDialog } from "./storage/CandidatesDialog";
import type { NativeTaskDialog } from "./storage/NativeTaskDialog";
import type { canChooseFolders, readTask, requestFolder, resolveTask } from "./storage/native";
import type { RecoveryDialog } from "./storage/RecoveryDialog";
import type { StoragePage } from "./storage/StoragePage";
import type {
  cancelScan,
  createRepository,
  detectDuplicates,
  detectStacks,
  emptyRepositoryTrash,
  listScans,
  loadCandidates,
  loadRecovery,
  loadStorageView,
  rebuildEvents,
  rebuildLocations,
  rebuildPeople,
  removeRepository,
  removeRepositoryMissing,
  removeStorageLocation,
  renameRepository,
  scanRepository,
} from "./storage/api";
import type { DetailsDialog } from "./storage/DetailsDialog";
import type { ActivityLog } from "./storage/ActivityLog";
import type { ScanHistoryDialog } from "./storage/ScanHistoryDialog";
import type { summarizeStorage } from "./storage/storageStatus";
import type { buildStorageView } from "./storage/viewModel";

export {};
