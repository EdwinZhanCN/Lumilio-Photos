/**
 * # Collections
 *
 * Collections owns the grouped ways of browsing the catalog: Albums, Folders,
 * Tags, Favourites, the Utilities views, Insights, and the entry surfaces of
 * People and Places. Person identity correction remains in People; asset
 * presentation remains in Assets. The Collections hub and the Home board are
 * retired: the sidebar lists the collections directly, and `/collections`
 * redirects to Albums.
 *
 * ## Grammars
 *
 * Every page here is one of two grammars. Pages made of media are Table pages:
 * the Albums index and {@link Places} are grids of cover tiles (one photograph,
 * title and count beneath), and a collection's detail page has a typographic
 * header (title, a line of facts, actions) above the media grid from Assets.
 * {@link AlbumDetails}, {@link PlaceDetails}, {@link FolderDetails},
 * {@link TagDetails}, {@link UtilityClassifierAlbum}, and
 * {@link Liked} compose {@link AssetBrowser} in its embedded form, which draws
 * only its controls and the wall because the page already owns the header; none
 * has a hero image. Pages made of facts are Ledger pages: {@link Folders} (a tree of rows
 * grouped by Repository), {@link Tags} (a sortable table), {@link Utilities}
 * (one group of derived views), and {@link Insights}.
 *
 * ## State
 *
 * Albums, folders, tag summaries, utility counts, and shooting statistics are
 * TanStack Query server state. The Albums index keeps only whether its create
 * dialog is open; the album detail keeps only which dialog or share request is
 * open. Repository scope comes from Repositories and is applied to every query
 * here; {@link ScopeSelect} shows it only when there is more than one
 * Repository. Gallery search, filters, sort, and viewer identity remain URL
 * state owned by Assets. Folder and tag route identities use
 * {@link encodeFolderKey}/{@link decodeFolderKey} and
 * {@link encodeTagKey}/{@link decodeTagKey} so paths and composite identities
 * survive navigation without a second store.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart TD
 *     SIDEBAR["Sidebar"] --> ALBUMS["Albums"]
 *     SIDEBAR --> FOLDERS["Folders"]
 *     SIDEBAR --> TAGS["Tags"]
 *     SIDEBAR --> LIKED["Favourites"]
 *     SIDEBAR --> UTILITIES["Utilities"]
 *     UTILITIES --> CLASSIFIERS["Documents, Receipts, Illustrations"]
 *     UTILITIES --> DUPLICATES["Duplicate review"]
 *     UTILITIES --> INSIGHTS["Insights"]
 *     ALBUMS --> BROWSER["AssetBrowser"]
 *     FOLDERS --> BROWSER
 *     TAGS --> BROWSER
 *     LIKED --> BROWSER
 *     CLASSIFIERS --> BROWSER
 * ```
 *
 * {@link AlbumFormModal} creates and edits an album in one dialog; the cover is
 * chosen by swapping the dialog body for the Assets picker, and a failure is
 * shown inside the dialog. On the album detail the title is renamed in place
 * with an inline edit; edit details, share, the field guide run, and delete sit
 * in a menu, and delete asks for confirmation because it cannot be undone.
 * {@link Duplicates} is a review workflow rather than an asset grid.
 *
 * ## Data
 *
 * {@link useAlbums} paginates real album entities.
 * {@link usePlaces} paginates named places grouped from reverse-geocoded
 * location clusters; {@link PlaceDetails} filters the wall by `place_key` and
 * links into the spatial Map view.
 * {@link useFolders}/{@link useFolderSummary} derive folder summaries from
 * repository storage paths and load a folder's subfolders only when its row is
 * opened. {@link useTagSummaries} groups tag usage by name and source, and
 * {@link useTagAssetCount} reads one tag's count for its page header.
 * {@link useUtilityCounts} gathers the counts the Utilities rows show, and only
 * those the API provides: Insights has none, so its row draws a dash. Edited
 * counts the list Studio keeps in this browser, and its page lists those edits as
 * cover tiles that open Studio, saying plainly that the list is browser-local. {@link UTILITY_CLASSIFIERS} defines the saved classifier constraints.
 * Favourites is the ordinary asset browse contract constrained by
 * `liked: true`.
 *
 * Insights reads {@link useFocalLengthStats}, {@link useCameraLensStats},
 * {@link useHourlyStats}, and {@link useYearStats}. Each section is a group of
 * rows with one neutral bar scaled to the largest value of its group. Assets
 * per year have no endpoint, so a year's count is the sum of its days.
 *
 * {@link useDuplicateSummary}, {@link useDuplicateGroupList}, and
 * {@link useDetectDuplicates} wrap the duplicate graph and its maintenance
 * command. Only {@link useDetectDuplicates} is exported from the root public
 * entry because Manage is its sole cross-feature consumer.
 *
 * @module
 */
import type { useAlbums } from "./api/useAlbums.ts";
import type {
  useDetectDuplicates,
  useDuplicateGroupList,
  useDuplicateSummary,
} from "./api/useDuplicates.ts";
import type { useFolderSummary, useFolders } from "./api/useFolders.ts";
import type { usePlaces } from "./api/usePlaces.ts";
import type {
  useCameraLensStats,
  useFocalLengthStats,
  useHourlyStats,
  useYearStats,
} from "./api/useShootingStats.ts";
import type { useTagAssetCount, useTagSummaries } from "./api/useTagSummaries.ts";
import type { useUtilityCounts } from "./api/useUtilityCounts.ts";
import type { ScopeSelect } from "./components/ScopeSelect.tsx";
import type AlbumDetails from "./flows/albums/AlbumDetailsFlow.tsx";
import type { AlbumFormModal } from "./flows/albums/components/AlbumFormModal.tsx";
import type FolderDetails from "./flows/folders/FolderDetailsFlow.tsx";
import type Folders from "./flows/folders/FoldersFlow.tsx";
import type Insights from "./flows/insights/InsightsFlow.tsx";
import type PlaceDetails from "./flows/places/PlaceDetailsFlow.tsx";
import type Places from "./flows/places/PlacesFlow.tsx";
import type TagDetails from "./flows/tags/TagDetailsFlow.tsx";
import type Tags from "./flows/tags/TagsFlow.tsx";
import type Duplicates from "./flows/utilities/DuplicatesFlow.tsx";
import type Liked from "./flows/utilities/LikedFlow.tsx";
import type UtilityClassifierAlbum from "./flows/utilities/UtilityClassifierFlow.tsx";
import type Utilities from "./flows/utilities/UtilitiesFlow.tsx";
import type { decodeFolderKey, encodeFolderKey } from "./model/folderKey.ts";
import type { decodeTagKey, encodeTagKey } from "./model/tagKey.ts";
import type { UTILITY_CLASSIFIERS } from "./model/utilityClassifiers.ts";
import type { AssetBrowser } from "../assets/index.ts";
