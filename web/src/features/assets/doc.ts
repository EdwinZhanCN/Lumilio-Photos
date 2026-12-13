/**
 * # Assets
 *
 * Assets owns catalog, Missing, and Trash browsing, reusable asset-set presentation,
 * selection, filtering, viewer inspection, and export/bulk asset actions.
 * Collection, People, Home, Share, Studio, and Lumilio reuse its reviewed
 * public surfaces instead of implementing another gallery or viewer.
 *
 * Every browsing page is a Table: one header row (title, count, a three-way
 * visual type switch for All, Photos, and Videos, then Sort, Repository scope,
 * Filter, and Select), applied filters as removable chips beneath it, and the
 * wall edge to edge. By default, {@link AssetBrowser} lists photos and videos
 * (leaving music and listening in Music); Audio can still be chosen from
 * {@link FilterTool} (surfacing as a removable chip) and is included by default
 * in file and lifecycle views (`includeAudio` for Trash, Missing, and Folders).
 * Selecting replaces the header row with {@link AssetsSelectionBar}. Scanning a
 * Repository is not here; it lives in Storage.
 *
 * ## State
 *
 * {@link useAssetBrowseRouteState} makes search, sort, and applied filters URL
 * state (`q` for text, `similar` for a catalog image query). Search has no
 * control of its own on the page: the top bar's one field navigates to `?q=`,
 * and the query is shown as the first removable chip, so text and semantic
 * search share one field and the Server decides by capability whether the
 * query is matched by meaning or by names, tags, and text. A picture is the one query that
 * cannot live in the URL: "Search by image…" in the Sort menu, present only while
 * Image Semantic Analysis is on and reachable, holds the chosen file in the page's
 * state and shows it as a removable chip named by the file. {@link FilterTool}
 * is a popover that keeps an unapplied draft in a local reducer and commits
 * normalized values to that route state; the type switch in
 * {@link BrowseHeaderControls} writes the same route state. Page constraints
 * are combined through {@link mergeAssetFilters}; constrained fields remain
 * locked and cannot be removed by user controls.
 *
 * {@link AssetBrowserScope} creates one scoped Zustand selection store through
 * {@link createAssetSelectionStore}. It holds only selected {@link BrowseItem}
 * identities and viewer-navigation callbacks. Asset collections, metadata, and
 * mutation results remain TanStack Query server state. The root `state/`
 * directory contains only migration from the retired persisted browse state.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart TD
 *     ROUTES["Assets / Missing / Trash / scoped routes"] --> SCOPE["AssetBrowserScope"]
 *     SCOPE --> BROWSER["AssetBrowser"]
 *     BROWSER --> SOURCE["catalog or pin source"]
 *     BROWSER --> GALLERY["Justified / Square gallery"]
 *     GALLERY --> VIEWER["AssetViewer"]
 *     VIEWER --> OCR["stored OCR inspection"]
 *     VIEWER --> EXPORT["AssetExportDialog"]
 *     VIEWER --> SPECIES["BioCLIP species reference"]
 *     PICKER["PhotoPicker"] --> SCOPE
 * ```
 *
 * {@link Assets} and {@link AssetsTrash} are thin route flows over
 * {@link AssetBrowser}; album, person, folder, tag, classifier, and pin
 * surfaces pass a constraint or source instead. A page that already draws its
 * own `TablePage` header passes `embedded`, and the browser then draws only
 * its controls row and the wall. {@link JustifiedGallery} and
 * {@link SquareGallery} share the same browse model and virtualize the mounted
 * viewport. {@link AssetViewer} keeps the logical primary as the carousel item
 * while allowing the active RAW/JPEG physical component to drive metadata and
 * actions. {@link FullScreenBasicInfo} owns the active PHOTO's bounded relation
 * query while its panel is mounted, and {@link OCRTextSection} presents stored
 * OCR Text Recognition output without triggering inference.
 * {@link AssetSimilarRail} previews visually similar media for the current
 * asset from the share/export menu; See all opens the main Repository view with
 * `?similar=`.
 *
 * The wall is justified rows at a 220 px target, 2 px gaps and square corners.
 * {@link MediaThumbnail} draws one tile: a video shows its poster with the
 * duration at the bottom right, an audio asset its artwork as a square or,
 * without artwork, its title and duration as text. A tile is a neutral field
 * until its picture is ready and the picture comes up once; a picture that
 * cannot load stays a neutral tile with a warning mark. The Server delivers no
 * colour placeholder yet, so the field is neutral (see `assetPlaceholder`).
 * Selecting insets the tile and gives it an accent ring.
 *
 * {@link TimeJumpControl} sits in the browse toolbar. It names the month the
 * wall is showing and opens a year-by-month heatmap built from
 * {@link useTimelineHistogram}. Choosing a month scrolls to it when that month
 * is already loaded, and otherwise reopens the wall at that month's list
 * offset. A quiet date hint appears at the wall's right edge only while the
 * wall is scrolling.
 *
 * Best matches: when a semantic search marks its cut (`top_items` with an
 * enabled `top_results_meta`), {@link JustifiedGallery} draws those results as
 * one row 1.5 times taller ({@link splitBestMatches}) and the wall continues
 * at the normal height. Nothing is labelled or scored; without Image Semantic
 * Analysis the wall is plain.
 *
 * {@link AssetViewer} is a Workbench on a solid black surround: one 48 px bar
 * (close, the date with its position beneath it when known, then favourite,
 * share, edit, download, info and more), previous and next at the edges on
 * hover, and a filmstrip for stacks only. Info is a 360 px {@link SidePanel}
 * that pushes the image, or a bottom Drawer on a narrow screen; it holds spec
 * strips and definition lists, tags, rating, OCR text and species reference.
 * The thumbnail itself grows to the image's place on opening and returns to
 * its tile on closing; the tile is found by its `data-asset-id`, and without
 * one, or under reduced motion, the viewer only fades. The bar's download and
 * more menus open {@link AssetExportDialog} for photo export and the Retry
 * Processing dialog. The shared PhotoExportDialog owns
 * format, quality, size, naming and the download lifecycle, defaulting to JPEG
 * at 92% and maximum available dimensions. Assets transcodes the unedited source
 * through the server, preserving compatible metadata and color profiles where
 * available. Original download bypasses conversion. Failed exports keep their
 * settings open for retry; only a successful browser download handoff closes them.
 * {@link PhotoPicker} is the isolated single-selection entry used by other
 * features and {@link PhotoPickerDialog} puts it in a large `Dialog`, while
 * {@link AssetPreviewGrid} is the finite dashboard-preview entry. Neither
 * exposes gallery implementation details.
 *
 * ## Data
 *
 * {@link useAssetBrowser} reads `/api/v1/assets/list` through
 * {@link useAssetsList} and switches to `/api/v1/assets/search` when search is
 * active, including `similar_to_asset_id` and
 * `/api/v1/assets/search/by-image`. Source adapters return
 * {@link AssetsViewResult}; rendering consumes
 * {@link BrowseGroup} and {@link BrowseItem}. The conversion helpers, including
 * {@link createBrowseGroupsFromBrowseItemDTOs}, compose physical files into
 * logical media items before presentation.
 * Manual image search, export, and download fetches use
 * {@link readProblemResponse}; UI flows localize the structured result and
 * visual-search recovery branches on exact Problem type rather than message
 * text.
 *
 * Missing and Trash reuse the lifecycle-constrained gallery. Missing is reached
 * from each Repository's Storage count. Moving to Trash and restoring are
 * reversible, so they run at once and the toast carries Undo; only the
 * irreversible commands (permanent delete, Empty trash, removing missing
 * entries) ask first, in a dialog that names the count. Trash restores a
 * selection in one command and reports non-overwriting destination names.
 * Empty trash is a quiet control in the header, present only while the view
 * holds something. Delete previews enumerate Assets, files, bytes,
 * Repositories, and the configured retention before the whole-selection
 * preflight.
 * {@link TrashHoldNotice} names the trashed files the Trash inherited from a
 * Repository opened, copied, or restored into this catalog: they are held out
 * of automatic deletion until the user restores them, deletes them
 * permanently, or keeps them with the normal retention, for the whole
 * Repository from the notice or for a selection through the bulk action.
 * The viewer reads typed availability Problems while metadata stays readable.
 * Lifecycle commands invalidate browse, Storage counts, and affected projections
 * even when a purge reports a partial failure.
 *
 * {@link useAssetMediaItem} resolves RAW/JPEG and Live Photo components.
 * {@link useAssetOCR} reads the generated asset-detail contract with only
 * `include_ocr=true`; SQLite relation data remains server state, and changing
 * the active physical component rekeys the query instead of copying OCR into
 * viewer-local state.
 * {@link useStackCarouselAssets} resolves one logical primary per burst/manual
 * stack member, and {@link MediaCompositionBadges} distinguishes composition
 * from stacking. BioCLIP output is normalized by
 * {@link parseSpeciesPrediction}; {@link SpeciesReferenceTrigger} fetches a
 * localized reference only when opened.
 *
 * {@link usePinAssetsView} adapts pin-scoped list/search endpoints to the same
 * browse contract. Durable mutations live in {@link useAssetActions}; bulk
 * commands use {@link useBulkAssetActions} and
 * {@link resolveBrowseSelectedAssetIds} so stacks can deliberately target the
 * representative or all members. The root `index.ts`, `map/index.ts`, and
 * `picker/index.ts` are the only cross-feature runtime entries.
 *
 * @module
 */
import type { useAssetActions } from "./api/useAssetActions.ts";
import type { useAssetMediaItem } from "./api/useAssetMediaItem.ts";
import type { useAssetOCR } from "./api/useAssetOCR.ts";
import type { useAssetsList } from "./api/useAssetsList.ts";
import type { usePinAssetsView } from "./api/usePinAssetsView.ts";
import type { useStackCarouselAssets } from "./api/useStackCarouselAssets.ts";
import type { AssetBrowser } from "./flows/browse/AssetBrowser.tsx";
import type { AssetPreviewGrid } from "./flows/browse/AssetPreviewGrid.tsx";
import type FilterTool from "./flows/browse/filtering/FilterTool.tsx";
import type JustifiedGallery from "./flows/browse/gallery/JustifiedGallery/JustifiedGallery.tsx";
import type { MediaCompositionBadges } from "./flows/browse/gallery/media/MediaCompositionBadges.tsx";
import type SquareGallery from "./flows/browse/gallery/SquareGallery/SquareGallery.tsx";
import type { useBulkAssetActions } from "./flows/browse/bulk-actions/useBulkAssetActions.ts";
import type { AssetBrowserScope } from "./flows/browse/selection/AssetBrowserScope.tsx";
import type { createAssetSelectionStore } from "./flows/browse/selection/selection.store.ts";
import type { BrowseHeaderControls } from "./flows/browse/header/BrowseHeaderControls.tsx";
import type { AssetsSelectionBar } from "./flows/browse/header/AssetsSelectionBar.tsx";
import type { TimeJumpControl } from "./flows/browse/ruler/TimeJumpControl.tsx";
import type MediaThumbnail from "./flows/browse/gallery/media/MediaThumbnail.tsx";
import type { useTimelineHistogram } from "./api/useTimelineHistogram.ts";
import type { splitBestMatches } from "./model/bestMatches.ts";
import type { useAssetBrowser } from "./flows/browse/useAssetBrowser.ts";
import type { useAssetBrowseRouteState } from "./flows/browse/useAssetBrowseRouteState.ts";
import type { SidePanel } from "@/components/page/SidePanel.tsx";
import type { AssetExportDialog } from "./flows/export/AssetExportDialog.tsx";
import type Assets from "./flows/library/AssetsFlow.tsx";
import type AssetsTrash from "./flows/trash/AssetsTrashFlow.tsx";
import type TrashHoldNotice from "./flows/lifecycle/TrashHoldNotice.tsx";
import type { AssetSimilarRail } from "./flows/viewer/AssetSimilarRail.tsx";
import type AssetViewer from "./flows/viewer/AssetViewer.tsx";
import type FullScreenBasicInfo from "./flows/viewer/info/FullScreenBasicInfo.tsx";
import type { OCRTextSection } from "./flows/viewer/info/OCRTextSection.tsx";
import type { SpeciesReferenceTrigger } from "./flows/viewer/SpeciesReferenceTrigger.tsx";
import type { parseSpeciesPrediction } from "./flows/viewer/fieldGuide.ts";
import type {
  createBrowseGroupsFromBrowseItemDTOs,
  resolveBrowseSelectedAssetIds,
} from "./model/browseItems.ts";
import type { mergeAssetFilters } from "./model/filter.ts";
import type PhotoPicker from "./picker/PhotoPicker.tsx";
import type { PhotoPickerDialog } from "./picker/PhotoPicker.tsx";
import type { AssetsViewResult, BrowseGroup, BrowseItem } from "./types.ts";
import type { readProblemResponse } from "../../lib/http-commons/problem.ts";
