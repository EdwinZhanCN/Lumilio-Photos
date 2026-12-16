/**
 * # Studio
 *
 * Studio owns editing a photograph: the develop sliders previewed through the
 * frozen shader, rotation and flips, the crop (presets and the box dragged on
 * the photo), a frame around it (border controls, scrim, camera brand logos,
 * and {@link FRAME_TEMPLATES} expanded from `/assets/{id}/exif` via
 * {@link extractFrameExif} and {@link expandTemplate}), text layers, undo,
 * saving the edit to the asset's sidecar, and export.
 *
 * ## State
 *
 * The adjustments ({@link Adjustments}) and their history live in the page;
 * {@link DEVELOP_GROUPS} defines the sliders and {@link developUniforms} feeds
 * the shader.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   StudioPage --> CropOverlay
 *   StudioPage --> FramePanel
 *   FramePanel --> expandTemplate
 *   StudioPage --> TextPanel
 *   StudioPage --> LogoOverlay
 *   TextPanel --> TextOverlay
 *   StudioPage --> ExportDialog
 *   StudioPage --> sidecarRequest
 * ```
 *
 * ## Data
 *
 * Save is `PUT /assets/{id}/sidecar` ({@link sidecarRequest}) with the text and
 * logo layers ({@link createTextLayer}, {@link createLogoLayer}, read back by
 * {@link normalizeLayers}); export runs the host's worker over the original,
 * composites any {@link CanvasScrim} and rasterized {@link matchBrand} marks
 * ({@link collectExportLogos}), and draws the layers. The crop is {@link createDefaultCropRect},
 * {@link moveCropRect} and {@link resizeCropRect}. Opening or saving an asset
 * records it with {@link recordRecentEdit}: the device's own list (nsh's
 * Storage) that Utilities' Edited shows. Text is set in web/'s seven bundled
 * families ({@link STUDIO_FONTS}, faces in {@link FONT_FACE_SOURCES}),
 * registered when Studio opens ({@link loadStudioFonts}).
 *
 * @module
 */
import type { CanvasScrim } from "./canvasSpec";
import type { CropOverlay } from "./CropOverlay";
import type { ExportDialog } from "./ExportDialog";
import type { expandTemplate } from "./expandTemplate";
import type { extractFrameExif } from "./frameExif";
import type { FramePanel } from "./FramePanel";
import type { FRAME_TEMPLATES } from "./frameTemplates";
import type { LogoOverlay, TextOverlay, TextPanel } from "./TextLayers";
import type { createLogoLayer, createTextLayer, normalizeLayers } from "./layers";
import type { collectExportLogos, matchBrand } from "./logoRegistry";
import type { StudioPage } from "./StudioPage";
import type { recordRecentEdit } from "./recentEdits";
import type { STUDIO_FONTS } from "./fonts";
import type { FONT_FACE_SOURCES } from "./fontFaces";
import type { loadStudioFonts } from "./loadFonts";
import type { createDefaultCropRect, moveCropRect, resizeCropRect } from "./cropMath";
import type { Adjustments, DEVELOP_GROUPS, developUniforms, sidecarRequest } from "./developConfig";

export {};
