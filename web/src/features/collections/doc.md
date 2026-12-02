# Collections

Collections owns the grouped ways of browsing the catalog: Albums, Folders,
Tags, Favourites, the Utilities views, Insights, and the entry surfaces of
People and Places. Person identity correction remains in People; asset
presentation remains in Assets. The Collections hub and the Home board are
retired: the sidebar lists the collections directly, and `/collections`
redirects to Albums.

## Grammars

Every page here is one of two grammars. Pages made of media are Table pages:
the Albums index and [Places](./flows/places/PlacesFlow.tsx) are grids of cover tiles (one photograph,
title and count beneath), and a collection's detail page has a typographic
header (title, a line of facts, actions) above the media grid from Assets.
[AlbumDetails](./flows/albums/AlbumDetailsFlow.tsx), [PlaceDetails](./flows/places/PlaceDetailsFlow.tsx), [FolderDetails](./flows/folders/FolderDetailsFlow.tsx),
[TagDetails](./flows/tags/TagDetailsFlow.tsx), [UtilityClassifierAlbum](./flows/utilities/UtilityClassifierFlow.tsx), and
[Liked](./flows/utilities/LikedFlow.tsx) compose [AssetBrowser](../assets/index.ts) in its embedded form, which draws
only its controls and the wall because the page already owns the header; none
has a hero image. Pages made of facts are Ledger pages: [Folders](./flows/folders/FoldersFlow.tsx) (a tree of rows
grouped by Repository), [Tags](./flows/tags/TagsFlow.tsx) (a sortable table), [Utilities](./flows/utilities/UtilitiesFlow.tsx)
(one group of derived views), and [Insights](./flows/insights/InsightsFlow.tsx).

## State

Albums, folders, tag summaries, utility counts, and shooting statistics are
TanStack Query server state. The Albums index keeps only whether its create
dialog is open; the album detail keeps only which dialog or share request is
open. Repository scope comes from Repositories and is applied to every query
here; [ScopeSelect](./components/ScopeSelect.tsx) shows it only when there is more than one
Repository. Gallery search, filters, sort, and viewer identity remain URL
state owned by Assets. Folder and tag route identities use
[encodeFolderKey](./model/folderKey.ts)/[decodeFolderKey](./model/folderKey.ts) and
[encodeTagKey](./model/tagKey.ts)/[decodeTagKey](./model/tagKey.ts) so paths and composite identities
survive navigation without a second store.

## Flows

```mermaid
flowchart TD
    SIDEBAR["Sidebar"] --> ALBUMS["Albums"]
    SIDEBAR --> FOLDERS["Folders"]
    SIDEBAR --> TAGS["Tags"]
    SIDEBAR --> LIKED["Favourites"]
    SIDEBAR --> UTILITIES["Utilities"]
    UTILITIES --> CLASSIFIERS["Documents, Receipts, Illustrations"]
    UTILITIES --> DUPLICATES["Duplicate review"]
    UTILITIES --> INSIGHTS["Insights"]
    ALBUMS --> BROWSER["AssetBrowser"]
    FOLDERS --> BROWSER
    TAGS --> BROWSER
    LIKED --> BROWSER
    CLASSIFIERS --> BROWSER
```

[AlbumFormModal](./flows/albums/components/AlbumFormModal.tsx) creates and edits an album in one dialog; the cover is
chosen by swapping the dialog body for the Assets picker, and a failure is
shown inside the dialog. On the album detail the title is renamed in place
with an inline edit; edit details, share, the field guide run, and delete sit
in a menu, and delete asks for confirmation because it cannot be undone.
[Duplicates](./flows/utilities/DuplicatesFlow.tsx) is a review workflow rather than an asset grid.

## Data

[useAlbums](./api/useAlbums.ts) paginates real album entities.
[usePlaces](./api/usePlaces.ts) paginates named places grouped from reverse-geocoded
location clusters; [PlaceDetails](./flows/places/PlaceDetailsFlow.tsx) filters the wall by `place_key` and
links into the spatial Map view.
[useFolders](./api/useFolders.ts)/[useFolderSummary](./api/useFolders.ts) derive folder summaries from
repository storage paths and load a folder's subfolders only when its row is
opened. [useTagSummaries](./api/useTagSummaries.ts) groups tag usage by name and source, and
[useTagAssetCount](./api/useTagSummaries.ts) reads one tag's count for its page header.
[useUtilityCounts](./api/useUtilityCounts.ts) gathers the counts the Utilities rows show, and only
those the API provides: Insights has none, so its row draws a dash. Edited
counts the list Studio keeps in this browser, and its page lists those edits as
cover tiles that open Studio, saying plainly that the list is browser-local. [UTILITY_CLASSIFIERS](./model/utilityClassifiers.ts) defines the saved classifier constraints.
Favourites is the ordinary asset browse contract constrained by
`liked: true`.

Insights reads [useFocalLengthStats](./api/useShootingStats.ts), [useCameraLensStats](./api/useShootingStats.ts),
[useHourlyStats](./api/useShootingStats.ts), and [useYearStats](./api/useShootingStats.ts). Each section is a group of
rows with one neutral bar scaled to the largest value of its group. Assets
per year have no endpoint, so a year's count is the sum of its days.

[useDuplicateSummary](./api/useDuplicates.ts), [useDuplicateGroupList](./api/useDuplicates.ts), and
[useDetectDuplicates](./api/useDuplicates.ts) wrap the duplicate graph and its maintenance
command. Only [useDetectDuplicates](./api/useDuplicates.ts) is exported from the root public
entry because Manage is its sole cross-feature consumer.
