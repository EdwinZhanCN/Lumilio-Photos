// What a person does with a whole subject.
import { addToAlbum } from "../assets/actions";
import { createAlbum } from "../collections/albums/api";

/** Assets that join a new album at the same time. */
const AT_ONCE = 6;

/**
 * Makes an album of `assets`, the first one its cover, and returns its id.
 * `joined` hears how many are in it; once `signal` says to stop, the album
 * keeps those it has.
 */
export async function saveAsAlbum(name: string, assets: string[], joined: (count: number) => void, signal: AbortSignal): Promise<number> {
  const album = await createAlbum({ album_name: name, description: "", cover_asset_id: assets[0] });
  let next = 0;
  let count = 0;
  const join = async () => {
    while (next < assets.length && !signal.aborted) {
      await addToAlbum(album.album_id, [assets[next++]!]);
      joined(++count);
    }
  };
  await Promise.all(Array.from({ length: AT_ONCE }, join));
  return album.album_id;
}
