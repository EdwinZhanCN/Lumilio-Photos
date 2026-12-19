/**
 * # People
 *
 * People owns the named and unnamed people the Server found: the list, a
 * person's page and wall, and correcting identities (merge, move or remove a
 * face, the cover).
 *
 * ## State
 *
 * Pages keep their people in local signals; a person's assets are the Assets
 * wall with `personId`.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   PeoplePage --> PersonPage
 *   PersonPage --> MergeDialog
 *   PersonPage --> FacesDialog
 * ```
 *
 * ## Data
 *
 * {@link listPeople}, {@link getPerson}, {@link patchPerson},
 * {@link mergePeople}, {@link personFaces}, {@link moveFace},
 * {@link removeFace} and {@link setPersonCover}.
 *
 * @module
 */
import type { FacesDialog } from "./FacesDialog";
import type { MergeDialog } from "./MergeDialog";
import type { PeoplePage } from "./PeoplePage";
import type { PersonPage } from "./PersonPage";
import type { getPerson, listPeople, mergePeople, moveFace, patchPerson, personFaces, removeFace, setPersonCover } from "./api";

export {};
