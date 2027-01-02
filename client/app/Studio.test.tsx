// Studio against stubbed facts: the viewer's Edit opens the asset in Studio,
// whose sliders change the develop; Reset all undoes them; Utilities' Edited
// lists it once it is saved. The preview's
// pixels are the packaged-site probe's (spikes/nsh/e2e-studio): images load
// outside the test's network stubs.
import { expect, open, test } from "nsh/test";

const base = "*";
const locks = { handlers: { "locks.acquire": "1", "locks.release": null } };
type Options = NonNullable<Parameters<typeof open>[1]>;
async function openApp(options: Options) {
  try {
    return await open("./App.tsx", { ...options, host: locks });
  } catch (error) {
    if ((error as { code?: string }).code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    return await open("./App.tsx", options);
  }
}
const me = { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } };
const id1 = "00000000-0000-4000-8000-000000000001";
const photo = {
  id: `media:${id1}`,
  type: "media_item",
  media_item: {
    media_item_id: id1,
    media_kind: "photo",
    composition: { component_count: 1, has_raw: false, has_jpeg: true, has_live_video: false },
    primary_asset: {
      asset_id: id1,
      content_id: id1,
      type: "PHOTO",
      original_filename: "IMG_1.jpg",
      taken_time: "2025-03-10T10:00:00Z",
      width: 3,
      height: 2,
      mime_type: "image/jpeg",
      file_size: 1,
      status: { state: "completed" },
    },
  },
};

test("Edit opens the asset in Studio; a slider changes the develop and Reset all undoes it", async () => {
  const saved: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
      [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
      [`GET ${base}/api/v1/assets/*/thumbnail*`]: { status: 200, headers: { "content-type": "image/svg+xml" }, body: '<svg xmlns="http://www.w3.org/2000/svg" width="3" height="2"/>' },
      [`PUT ${base}/api/v1/assets/${id1}/sidecar*`]: (request: { body?: string | null }) => {
        saved.push(request.body ?? "");
        return { body: {} };
      },
      [`GET ${base}/api/v1/assets/edited*`]: () => ({
        body: { assets: saved.map(() => ({ asset_id: id1, original_filename: "IMG_1.jpg", edited_at: "2026-01-01T00:00:00Z" })), total: saved.length, limit: 20, offset: 0 },
      }),
      [`GET ${base}/api/v1/assets/${id1}*`]: { body: photo.media_item.primary_asset },
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [photo], limit: 50, offset: 0, total_visible: 1 } },
      [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [{ month: "2025-03", count: 1, offset: 0 }], total_visible: 1 } },
    },
  });
  await app.press("label:Photo: IMG_1.jpg");
  await app.press("label:Edit");
  await app.waitFor("label:Exposure");
  expect(app.enabled("label:Reset all adjustments")).toBe(false);
  // Drag the slider's thumb to the right.
  // The preset list can put Exposure below the fold. Web drags start at
  // the actual screen position, so reveal the thumb before dragging it.
  const thumb = app.layout("label:Exposure");
  if (thumb?.clipped) await app.scroll("label:Exposure", thumb.y - 500);
  await app.waitUntil(() => app.layout("label:Exposure")?.clipped === false);
  await app.wait(350);
  await app.drag("label:Exposure", { x: 80 });
  await app.waitUntil(() => app.enabled("label:Reset all adjustments"));
  // The readout beside Exposure shows the new stops (two decimals, above 0).
  expect(app.texts().some((text) => /^\d\.\d\d$/.test(text) && Number(text) > 0)).toBe(true);
  await app.press("label:Reset all adjustments");
  await app.waitUntil(() => !app.enabled("label:Reset all adjustments"));
  expect(app.texts()).toContain("0.00");
  await app.press("label:Rotate right");
  await app.waitUntil(() => app.enabled("label:Reset all adjustments"));
  // Undo steps back through the edits: the turn, then the reset.
  await app.press("label:Undo");
  await app.waitUntil(() => !app.enabled("label:Reset all adjustments"));
  await app.press("label:Undo");
  await app.waitUntil(() => app.enabled("label:Reset all adjustments"));
  expect(app.texts().some((text) => /^\d\.\d\d$/.test(text) && Number(text) > 0)).toBe(true);
  // The whole drag was one step (Slider's onChangeEnd closes it): one more
  // Undo is back where Studio opened, not at a value the drag passed.
  await app.press("label:Undo");
  await app.waitUntil(() => !app.enabled("label:Reset all adjustments"));
  expect(app.texts()).toContain("0.00");
  // The Server lists a saved edit, which Utilities counts and Edited shows.
  await app.press("label:Rotate right");
  await app.press("label:Save");
  await app.waitUntil(() => saved.length === 1);
  await app.press("label:Utilities");
  await app.waitFor("text:1 asset");
  await app.press("label:Edited");
  await app.press("label:IMG_1.jpg");
  await app.waitFor("label:Exposure");
});

test("Studio expands frame presets from EXIF, previews scrim and logo overlays, and clears/undoes them", async () => {
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
      [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
      [`GET ${base}/api/v1/assets/*/thumbnail*`]: { status: 200, headers: { "content-type": "image/svg+xml" }, body: '<svg xmlns="http://www.w3.org/2000/svg" width="3" height="2"/>' },
      [`PUT ${base}/api/v1/assets/${id1}/sidecar*`]: { body: {}, delay: 1000 },
      [`GET ${base}/api/v1/assets/${id1}/exif*`]: {
        body: {
          asset_id: id1,
          exif_raw: { Make: "Hasselblad", Model: "X2D 100C", LensModel: "XCD 55V", FocalLength: "55 mm", FNumber: 2.5, ExposureTime: "1/250", ISO: 64 },
        },
      },
      [`GET ${base}/api/v1/assets/${id1}*`]: { body: photo.media_item.primary_asset },
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [photo], limit: 50, offset: 0, total_visible: 1 } },
      [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [{ month: "2025-03", count: 1, offset: 0 }], total_visible: 1 } },
    },
  });
  await app.press("label:Photo: IMG_1.jpg");
  await app.press("label:Edit");
  // web/'s presets live in the Frame tool of the rail.
  await app.press("label:Frame");
  await app.waitFor("label:Full");
  await app.waitUntil(() => !app.texts().includes("This photo has no camera EXIF, so presets that print camera details will come out sparse."));

  // Info bar · Full expands model, lens, EXIF line, and Hasselblad symbol logo.
  await app.press("label:Full");
  await app.waitFor("id:studio-frame");
  await app.waitFor("text:X2D 100C");
  expect(app.texts()).toContain("XCD 55V");
  expect(app.count("id:studio-logo-hasselblad-symbol")).toBe(1);

  // On photo · Settings only sets a scrim and removes padded frame margin.
  await app.press("label:Settings only");
  await app.waitFor("id:studio-scrim");
  expect(app.count("id:studio-logo-hasselblad-symbol")).toBe(0);
  expect(app.texts()).toContain("Aperture | f/2.5       Shutter | 1/250s       ISO | 64");

  // Remove the frame while Save is in flight. Only the submitted edit is
  // saved, so removing the frame stays dirty until Undo restores it.
  await app.press("label:Save");
  expect(app.enabled("label:Save")).toBe(false);
  await app.press("label:Remove frame");
  await app.waitUntil(() => app.count("id:studio-frame") === 0);
  expect(app.count("id:studio-scrim")).toBe(0);
  await app.waitFor("text:Sidecar saved");
  expect(app.enabled("label:Save")).toBe(true);
  await app.press("label:Undo");
  await app.waitFor("id:studio-scrim");
  expect(app.count("id:studio-logo-hasselblad-symbol")).toBe(0);
  expect(app.enabled("label:Save")).toBe(false);
});
