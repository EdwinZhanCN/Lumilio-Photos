/**
 * # People
 *
 * People owns recognized identities, person detail, and the correction tools
 * for face clusters. Collections owns the people rail/grid entry; Assets owns
 * photo presentation. AI clustering is assistive, while user corrections are
 * durable authority.
 *
 * ## State
 *
 * People lists, details, faces, and mutations remain TanStack Query server
 * state. The list read follows {@link usePeople}'s browse scope, but person
 * detail and mutations are owner-scoped rather than repository-scoped because
 * one identity can span repositories.
 *
 * Face selection and merge targets are dialog-local interaction. No person or
 * face collection is mirrored into Context, Zustand, URL state, or browser
 * persistence.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart TD
 *     COLLECTIONS["Collections people entry"] --> DETAIL["PersonDetails"]
 *     DETAIL --> HEADER["64 px circle, InlineEdit name, count"]
 *     DETAIL --> PHOTOS["AssetBrowser"]
 *     DETAIL --> FACES["PersonFacesDialog"]
 *     DETAIL --> MERGE["PersonMergeDialog"]
 *     FACES --> PICKER["PersonPicker"]
 *     MERGE --> PICKER
 * ```
 *
 * {@link PersonDetails} is a Table page: a typographic header led by the
 * person's 64 px circle, the name edited in place, the count, then a
 * person-constrained {@link AssetBrowser}. The gallery contains assets, not
 * face crops. Face review is {@link PersonFacesDialog}: crops chosen by
 * pressing, with cover, move, and remove. {@link PersonMergeDialog} folds other
 * people into this one after a confirmation. {@link PersonPicker} is the
 * searchable list both share.
 *
 * ## Data
 *
 * {@link usePeople} lists summaries and exposes the optional hidden-person
 * view. {@link usePersonDetails} and {@link usePersonFaces} load one identity
 * and its face memberships. {@link useSetPersonCover},
 * {@link useMoveFace}, {@link useRemoveFaceFromPerson},
 * {@link useMergePeople}, and {@link useSetPersonHidden} own correction
 * mutations and invalidation.
 *
 * Moves and merges preserve manual assignments so a later clustering rebuild
 * cannot discard user corrections. Removing a face detaches its membership;
 * original media is never modified. The root `index.ts` exports only list,
 * rebuild, and summary contracts needed by Collections and Manage. The People
 * index page itself lives in Collections and shows one sentence with a link to
 * Processing while Person Recognition is unavailable.
 *
 * @module
 */
import type {
  useMergePeople,
  useMoveFace,
  usePeople,
  usePersonDetails,
  usePersonFaces,
  useRemoveFaceFromPerson,
  useSetPersonCover,
  useSetPersonHidden,
} from "./api/usePeople.ts";
import type PersonDetails from "./flows/detail/PersonDetailsFlow.tsx";
import type PersonFacesDialog from "./flows/detail/PersonFacesDialog.tsx";
import type PersonPicker from "./flows/detail/PersonPicker.tsx";
import type PersonMergeDialog from "./flows/detail/PersonMergeDialog.tsx";
import type { AssetBrowser } from "../assets/index.ts";

export {};
