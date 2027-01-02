/**
 * # Collections
 *
 * Collections owns the grouped ways of browsing: Albums, Folders, Tags,
 * Favourites, the Utilities views (the classifiers, Edited and Insights) and
 * Duplicates. Each page over assets is the Assets wall with a constraint.
 *
 * ## State
 *
 * Pages keep their lists in local signals; an album's assets are the wall with
 * `albumId`. Folder and tag keys round-trip through `model/keys`. Albums,
 * Tags, Folders, Utilities, Duplicates, Insights and a tag's or classifier's
 * count follow the browse scope (the Repository picked in `ScopeSelect`); an
 * album spans Repositories, so its page never filters by it. Folders, each
 * Insights section and the count ({@link useTagAssetCount}) load as resources
 * (an async `computed`) on the scope: a new scope aborts the load it
 * replaces, so an older scope's answer never lands over a newer one's.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   AlbumsPage --> AlbumPage
 *   AlbumsPage --> AlbumFormDialog
 *   TagsPage --> TagPage
 *   FoldersPage --> FolderPage
 *   UtilitiesPage --> LikedPage
 *   UtilitiesPage --> ClassifierPage
 *   UtilitiesPage --> DuplicatesPage
 *   UtilitiesPage --> EditedPage
 *   UtilitiesPage --> InsightsPage
 * ```
 *
 * ## Data
 *
 * Albums are {@link listAlbums}, {@link createAlbum}, {@link updateAlbum},
 * {@link deleteAlbum}, {@link removeFromAlbum} and, for a field guide,
 * {@link rebuildFieldGuide}; the walls read the Assets browse contract with
 * their constraint, and a tag's page header reads {@link tagAssetCount}.
 * Duplicates compares a set's candidates by {@link candidateFacts} and quiets
 * the facts {@link differingFacts} finds equal. Edited is the Server's
 * list of the assets with a saved Studio edit ({@link loadEdited}), whichever
 * device made it. Insights reads the `/stats` endpoints
 * under the Repository scope: {@link loadFocal}, {@link loadCameras},
 * {@link loadHours}, and {@link loadYears}, which sums each available year's
 * days.
 *
 * @module
 */
import type { AlbumFormDialog } from "./albums/AlbumFormDialog";
import type { AlbumPage } from "./albums/AlbumPage";
import type { AlbumsPage } from "./albums/AlbumsPage";
import type { createAlbum, deleteAlbum, listAlbums, rebuildFieldGuide, removeFromAlbum, updateAlbum } from "./albums/api";
import type { candidateFacts, differingFacts } from "./duplicates/candidateFacts";
import type { tagAssetCount, useTagAssetCount } from "./tags/api";
import type { DuplicatesPage } from "./duplicates/DuplicatesPage";
import type { FolderPage, FoldersPage } from "./folders/FoldersPage";
import type { TagPage } from "./tags/TagPage";
import type { TagsPage } from "./tags/TagsPage";
import type { ClassifierPage, LikedPage } from "./utilities/CollectionWall";
import type { UtilitiesPage } from "./utilities/UtilitiesPage";
import type { loadEdited } from "./utilities/edited";
import type { EditedPage } from "./utilities/EditedPage";
import type { InsightsPage } from "./insights/InsightsPage";
import type { loadCameras, loadFocal, loadHours, loadYears } from "./insights/insights";

export {};
