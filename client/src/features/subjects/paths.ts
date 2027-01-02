// Where a subject is in the app, and who may go there.
import { user } from "../auth/state";

/** Subjects are only an administrator's for now: their names are not checked on real photographs yet. */
export const canSeeSubjects = () => user()?.role === "admin";

const ROOT = "/collections/subjects";

/** The map with a subject chosen, or none. */
export const subjectOnMap = (id: string | null) => (id ? `${ROOT}?subject=${id}` : ROOT);
/** The subject the map's path names. */
export const chosenIn = (path: string) => new URLSearchParams(path.split("#")[0]!.split("?")[1] ?? "").get("subject");
/** A subject's wall. */
export const subjectWall = (id: string) => `${ROOT}/${id}`;

/**
 * An asset opened from the map, in its subject's wall, or among all assets
 * when it is in none. The address says where
 * it was opened, so that closing it goes back to the map as it was (`chosen`,
 * none for the whole map).
 */
export const assetOnMap = (subject: string | null, asset: string, chosen: string | null) => `${subject ? subjectWall(subject) : "/assets"}/${asset}?map=${chosen ?? ""}`;
/** Where an asset opened from the map goes back to; undefined for one opened in the wall. */
export function backToMap(path: string): string | undefined {
  const chosen = new URLSearchParams(path.split("#")[0]!.split("?")[1] ?? "").get("map");
  return chosen === null ? undefined : subjectOnMap(chosen || null);
}
