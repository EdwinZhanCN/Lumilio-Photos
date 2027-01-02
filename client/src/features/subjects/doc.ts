/**
 * # Subjects
 *
 * Subjects owns the person's own collection as Lumi understands it: the map of
 * meaning, where assets that mean the same sit together, the subjects Lumi
 * divides it into, and a subject's wall. What each capability has read for the
 * whole Server, and the nodes, are Settings, AI. Only administrators see it
 * for now ({@link canSeeSubjects}).
 *
 * ## State
 *
 * The chosen subject is in the address (`/collections/subjects?subject=`), so
 * a link from the viewer's info panel, the breadcrumb of a wall and the map's
 * own presses all choose it the same way. An asset opened from the map is in
 * its subject's wall ({@link assetOnMap}), and its address says to close back
 * to the map.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   SubjectsPage --> MeaningMap
 *   SubjectsPage --> SubjectList
 *   SubjectsPage --> SubjectDetail
 *   SubjectDetail --> SubjectPage
 *   MeaningMap --> viewer["Asset viewer"]
 * ```
 *
 * ## Data
 *
 * The map ({@link readMeaningMap}, `/lumen/map`) is read whole once for each
 * revision the Server computes; every 5 s the assets that joined it since, and
 * every 15 s those Lumi has still to read. {@link MeaningMap} draws it:
 * {@link Points} holds the assets in columns, and a drawing is made when the
 * camera comes to rest or leaves what is drawn, not for every frame. Small
 * pictures are drawn from {@link Sheets}, 64 assets to one image
 * (`/assets/thumbnail-sheet`); larger ones are the assets' own thumbnails.
 * While the assets are too small for pictures, {@link placeNames} gives each
 * subject a cover: the asset nearest its middle ({@link readCovers}).
 *
 * A subject's wall is the Assets page with the filter `region_id`. Renaming
 * and hiding go to `/lumen/map/regions/{id}`; the Server keeps both when it
 * computes the map again. {@link saveAsAlbum} copies a subject into an album,
 * which later changes of the map leave alone.
 *
 * @module
 */
import type { MeaningMap } from "./MeaningMap";
import type { SubjectPage } from "./SubjectPage";
import type { SubjectDetail, SubjectList } from "./SubjectPanel";
import type { SubjectsPage } from "./SubjectsPage";
import type { saveAsAlbum } from "./api";
import type { readMeaningMap } from "./data";
import type { assetOnMap, canSeeSubjects } from "./paths";
import type { placeNames, readCovers } from "./regions";
import type { Points } from "./scene";
import type { Sheets } from "./sheets";

export {};
