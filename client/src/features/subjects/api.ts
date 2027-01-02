// What a person does with a whole subject.
import { libraryChanged } from "../../lib/libraryVersion";
import { joinAlbum } from "../assets/actions";
import { createAlbum } from "../collections/albums/api";

/** Assets that join a new album at the same time. */
const AT_ONCE = 6;

/** What became of an album: how many assets are in it, and how many could not be added. */
export type SavedAlbum = { id: number; joined: number; failed: number };

/**
 * Makes an album of `assets`, the first one its cover. `progress` hears how
 * many are in it. One the Server no longer has (it went to the Trash meanwhile)
 * is counted, and the rest go on. After any other failure, and once `signal`
 * says to stop, the album keeps those it has.
 */
export async function saveAsAlbum(name: string, assets: string[], progress: (count: number) => void, signal: AbortSignal): Promise<SavedAlbum> {
  const album = await createAlbum({ album_name: name, description: "", cover_asset_id: assets[0] });
  let next = 0;
  let joined = 0;
  let failed = 0;
  let broken = false;
  const join = async () => {
    while (next < assets.length && !signal.aborted && !broken) {
      try {
        await joinAlbum(album.album_id, assets[next++]!);
        progress(++joined);
      } catch (error) {
        failed++;
        if ((error as { status?: number }).status !== 404) broken = true;
      }
    }
  };
  await Promise.all(Array.from({ length: AT_ONCE }, join));
  // Once, not for each of thousands.
  libraryChanged();
  return { id: album.album_id, joined, failed };
}
