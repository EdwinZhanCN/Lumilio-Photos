// web/test/assets.ts: a complete active, processed photo as the Server
// serializes it; a test overrides only the facts it exercises.
import type { Asset } from "../lib/assets";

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
