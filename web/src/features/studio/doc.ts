/**
 * # Studio
 *
 * Studio owns the authenticated `/studio` workbench for non-destructive photo
 * editing. It is entered from a photograph (the viewer's Edit action links to
 * `/studio?assetId=`), edits sidecar instructions, renders a preview, and
 * exports a new file without changing the preserved original.
 *
 * ## Layout
 *
 * Studio is a Workbench: the canvas fills the page on the achromatic
 * `media-surround`, and everything drawn around it uses the on-media tokens.
 * {@link StudioEditor} wraps the page in `data-theme="dark"` so the form
 * primitives inside take the neutral dark set whatever the app theme is.
 * {@link TopBar} is the one bar (back, asset name and save state, undo,
 * compare, save, and the single ink Export button). {@link ToolRail} lists the
 * tools as icons with tooltips on the left, with the accent marker only on the
 * selected one; below `md` it becomes a bottom row. {@link EditorPanel} docks
 * the selected tool's properties as a 360 px side panel that pushes the canvas,
 * and raises the same content as a bottom sheet on narrow screens. Closing the
 * panel leaves only the canvas and the bars. {@link StatusBar} carries zoom,
 * output dimensions and the render backend, and says a failure in a row above
 * it instead of floating over the picture.
 *
 * ## State
 *
 * {@link StudioEditMvp} is the route: an `assetId` query parameter opens
 * {@link StudioEditor}; without one it shows a single sentence and the asset
 * picker ({@link PhotoPicker}). Back returns to the previous entry in the
 * app's history. The landing page with tool cards is retired.
 *
 * {@link StudioEditor} owns the active session: asset metadata, normalized
 * adjustments, undo history, preview URLs, and save/export status.
 * {@link useComposition} separately owns the canvas treatment, layers,
 * template previews, and logo rasterization. Durable instructions combine
 * {@link StudioEditAdjustments} and {@link StudioComposition} in
 * {@link LumilioSidecarV1}.
 *
 * Recent-edit shortcuts are refresh-safe convenience state stored under
 * {@link STUDIO_RECENT_EDITS_KEY}. {@link useRecentEdits} is the public hook the
 * "Edited" view of Utilities reads; {@link readRecentEdits},
 * {@link recordRecentEdit}, and {@link clearRecentEdits} retain only asset
 * identity, display metadata, and timestamps; losing them does not lose the
 * sidecar or original media.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *     VIEWER["Viewer: Edit"] --> ROUTE["/studio?assetId="]
 *     ROUTE --> SHELL["StudioEditMvp"]
 *     SHELL --> PICKER["PhotoPicker"]
 *     SHELL --> EDITOR["StudioEditor"]
 *     EDITOR --> WORKER["Render worker"]
 *     WORKER --> DEVELOP["DevelopEngine"]
 *     DEVELOP --> GEOMETRY["applyGeometry"]
 *     GEOMETRY --> COMPOSE["composeStudioImage"]
 *     EDITOR --> SIDECAR["LumilioSidecarV1"]
 *     EDITOR --> EXPORT["PhotoExportDialog"]
 * ```
 *
 * Preview rendering transfers the visible canvas and source blob to a worker.
 * {@link DevelopEngine} applies pixel adjustments in WebGL2,
 * {@link applyGeometry} applies crop/rotation/flip, and
 * {@link composeStudioImage} draws the canvas treatment and layers in 2D.
 * Slider previews stay on the GPU; only export encodes a blob.
 *
 * {@link PhotoExportDialog} shares format, quality, size, naming and download lifecycle
 * with Fullscreen. Defaults are JPEG at 92% and maximum available dimensions.
 * The dialog shows the output pixel dimensions and file name as the choices
 * change; no byte estimate is shown because the file is encoded only on export.
 * It cannot be dismissed while an export runs, and a failure is shown inside it
 * with the settings kept. Export snapshots the current edits without saving them.
 * Size choices apply to the final cropped, rotated, framed image.
 * {@link studioExportSize} prevents upscaling and respects GPU limits, then
 * {@link preserveExif} copies compatible EXIF to the rendered output with an
 * upright orientation and corrected dimensions. Metadata preservation is best-effort;
 * failures warn after download. Studio PNG does not copy source metadata.
 *
 * ## Data
 *
 * Asset metadata, source media, EXIF, and sidecars come from authenticated
 * asset endpoints. A sidecar stores edit instructions, not rendered pixels:
 * adjustments transform the source, while composition is drawn around or on
 * top of that result.
 *
 * {@link CropOverlay} edits displayed geometry and
 * {@link mapRectDisplayedToSource} commits a source-pixel crop; its handles and
 * the text overlay's are on-media white with a scrim outline, and only the
 * handle being dragged takes the accent. {@link estimateDepthField} optionally
 * supplies a self-hosted WebGPU depth field for layer occlusion; absence of
 * WebGPU or the model simply disables that effect. {@link applyTemplate}
 * expands declarative frame templates into the same canvas and layer data used
 * by manual edits.
 *
 * The feature's public entry is `index.ts`: {@link useRecentEdits} and the
 * `studioPath` link builder. The application router owns the route, and worker,
 * rendering, editor, crop, depth, frame, and export details remain
 * feature-private.
 *
 * @module
 */
import type { studioExportSize } from "./modules/rendering/exportSize.ts";
import type PhotoPicker from "../assets/picker/index.ts";
import type { PhotoExportDialog } from "../../components/PhotoExportDialog/PhotoExportDialog.tsx";
import type { CropOverlay } from "./flows/editor/crop/CropOverlay.tsx";
import type { StudioEditor } from "./flows/editor/StudioEditor.tsx";
import type { useComposition } from "./flows/editor/useComposition.ts";
import type { TopBar } from "./flows/editor/TopBar.tsx";
import type { ToolRail } from "./flows/editor/ToolRail.tsx";
import type { EditorPanel } from "./flows/editor/EditorPanel.tsx";
import type { StatusBar } from "./flows/editor/StatusBar.tsx";
import type { useRecentEdits } from "./state/useRecentEdits.ts";
import type { StudioEditMvp } from "./flows/workspace/StudioWorkspaceFlow.tsx";
import type {
  STUDIO_RECENT_EDITS_KEY,
  clearRecentEdits,
  readRecentEdits,
  recordRecentEdit,
} from "./state/recentEdits.ts";
import type {
  LumilioSidecarV1,
  StudioComposition,
  StudioEditAdjustments,
} from "./model/editTypes.ts";
import type { composeStudioImage } from "./modules/rendering/composeStudioImage.ts";
import type { mapRectDisplayedToSource } from "./modules/rendering/coordinateSystem.ts";
import type { DevelopEngine } from "./modules/rendering/developEngine.ts";
import type { applyGeometry } from "./modules/rendering/geometry.ts";
import type { preserveExif } from "./modules/export/exif.ts";
import type { estimateDepthField } from "./modules/depth/depthEstimation.ts";
import type { applyTemplate } from "./modules/frame/applyTemplate.ts";

export {};
