/**
 * # Assets
 *
 * Assets owns the photo and video wall: browsing the catalog by date, type,
 * filters and search, selection and its actions, the Trash, and the viewer.
 * Collections, People, Places and Events reuse the wall through
 * {@link AssetsPage} and {@link AssetsWall} with their own constraints.
 *
 * ## State
 *
 * {@link createBrowse} owns one wall's pages, groups and justified rows; the
 * route (path and query) is the source of filters and the opened asset. The
 * viewer ({@link AssetViewer}) reads the browse it was opened from; an asset
 * the loaded pages lack (opened from the map or a link) is looked for page
 * by page, and one the wall does not hold closes the viewer, as in web/.
 * web/ scopes the viewer dark; nsh's appearance is the app's, so the viewer
 * holds it dark (`holdDarkScheme`) while it covers the app, and its menus,
 * popovers and dialogs are dark with it.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   AssetsPage --> createBrowse
 *   createBrowse --> AssetsWall
 *   AssetsWall --> AssetViewer
 *   AssetViewer --> SimilarRail
 *   AssetsWall --> loadStackAssets
 *   loadStackAssets --> fixedBrowse
 *   fixedBrowse --> AssetViewer
 *   AssetsPage --> FilterTool
 *   AssetsPage --> actions["Selection actions"]
 * ```
 *
 * ## Data
 *
 * The wall reads `/assets/list` and `/assets/search` (text, or `?similar=`
 * by an asset, which {@link SimilarRail} previews); the time ruler reads
 * {@link loadTimelineHistogram}. Selection actions are {@link setLiked},
 * {@link setRating}, {@link addToAlbum}, {@link addTags}, {@link stackAssets}
 * and {@link downloadAssets}; the Trash is {@link trashAssets},
 * {@link restoreAssets}, {@link deleteAssetsPermanently} and {@link emptyTrash}.
 *
 * @module
 */
import type { AssetsPage } from "./AssetsPage";
import type { AssetsWall } from "./AssetsWall";
import type { addTags, addToAlbum, downloadAssets, setLiked, setRating, stackAssets } from "./actions";
import type { createBrowse } from "./browse";
import type { FilterTool } from "./filtering/FilterTool";
import type { deleteAssetsPermanently, emptyTrash, restoreAssets, trashAssets } from "./lifecycle";
import type { loadTimelineHistogram } from "./timeline";
import type { AssetViewer } from "./viewer/AssetViewer";
import type { SimilarRail } from "./viewer/SimilarRail";
import type { fixedBrowse, loadStackAssets } from "./stack";

export {};
