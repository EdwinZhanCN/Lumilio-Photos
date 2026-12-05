import type { Asset } from "@/lib/assets/types";
import type { components } from "@/lib/http-commons/schema.d.ts";

type Album = components["schemas"]["GetAlbumResponseDTO"];

/**
 * A complete active, processed photo as the Server serializes it. A test
 * overrides only the facts it exercises, so the fixture keeps up with the
 * contract's required fields in one place.
 */
export function assetFixture(overrides: Partial<Asset> = {}): Asset {
  return {
    asset_id: "00000000-0000-4000-8000-000000000001",
    content_id: "00000000-0000-4000-8000-0000000000c1",
    type: "PHOTO",
    original_filename: "photo.jpg",
    mime_type: "image/jpeg",
    upload_time: "2024-01-01T00:00:00Z",
    lifecycle_state: "active",
    status: { state: "completed" },
    owner_id: null,
    width: null,
    height: null,
    duration: null,
    specific_metadata: {},
    ...overrides,
  };
}

/** A default album owned by user 1, with no description or cover. */
export function albumFixture(overrides: Partial<Album> = {}): Album {
  return {
    album_id: 1,
    album_name: "Album",
    album_type: "default",
    asset_count: 0,
    cover_asset_id: null,
    description: null,
    user_id: 1,
    created_at: "2024-01-01T00:00:00Z",
    updated_at: "2024-01-01T00:00:00Z",
    ...overrides,
  };
}
