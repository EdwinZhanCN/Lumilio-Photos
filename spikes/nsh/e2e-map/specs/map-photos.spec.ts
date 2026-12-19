// A probe-stack check, not a frozen spec: photos with GPS (EXIF written by
// e2e-events/support/exif.ts) show on the Map as web/'s photo markers. Opened
// at a URL viewport (lat, lng, zoom) over two nearby photos, the map draws a
// cluster thumbnail with its count; pressing it zooms in until the photos
// part, and pressing a photo opens it. The viewport stays in the URL; the
// opened photo's info shows its place, OCR section and EXIF, and its More
// actions retry processing and add it to an album. The location filter keeps
// the photos inside a picked box. Insights counts them by year. Move to
// Trash shows the deletion preview, then trashes one. Storage's Scan history
// and Details read the Primary Repository.
import { expect, test } from "playwright/test";
import { LoginPage } from "../../e2e-ported/pages/login.page";
import { withExif } from "../../e2e-events/support/exif";

const shots = [
  { name: "kyoto-a", colour: "#c0392b", latitude: 35.0116, longitude: 135.7681 },
  { name: "kyoto-b", colour: "#2471a3", latitude: 35.0127, longitude: 135.7702 },
  { name: "lisbon", colour: "#229954", latitude: 38.7223, longitude: -9.1393 },
];

test("located photos show as clustered photo markers that open the photo", async ({ page, browser, request }) => {
  test.setTimeout(180_000);
  const username = process.env.PROBE_USERNAME!;
  const password = process.env.PROBE_PASSWORD!;
  const { token } = (await (await request.post("/api/v1/auth/login", { data: { username, password } })).json()) as { token: string };
  const auth = { authorization: `Bearer ${token}` };
  const painter = await browser.newPage();
  await painter.setViewportSize({ width: 300, height: 200 });
  const stamp = Date.now();
  for (const shot of shots) {
    await painter.setContent(`<body style="margin:0;background:${shot.colour}"></body>`);
    const jpeg = withExif(await painter.screenshot({ type: "jpeg", quality: 90 }), { taken: "2025:04:01 10:00:00", latitude: shot.latitude, longitude: shot.longitude });
    const upload = await request.post("/api/v1/assets", { headers: auth, multipart: { file: { name: `${shot.name}-${stamp}.jpg`, mimeType: "image/jpeg", buffer: jpeg } } });
    expect(upload.ok(), await upload.text()).toBe(true);
  }
  await painter.close();
  type Points = { points?: { asset_id: string; original_filename: string }[] };
  let points: Points["points"] = [];
  await expect
    .poll(async () => {
      points = ((await (await request.get("/api/v1/assets/map-points?limit=100&west=-180&south=-90&east=180&north=90", { headers: auth })).json()) as Points).points ?? [];
      return points.length;
    }, { timeout: 120_000, intervals: [1000, 2000] })
    .toBe(3);

  await new LoginPage(page).signIn(username, password);
  await page.goto("/collections/map?lat=35.0121&lng=135.7690&zoom=12");
  const map = page.frameLocator('[data-testid="places-map"] iframe, iframe[data-testid="places-map"]');
  const cluster = map.locator(".ph", { has: map.locator("b", { hasText: "2" }) });
  await expect(cluster).toBeVisible({ timeout: 30_000 });
  await cluster.click();
  await expect(map.locator(".ph img")).toHaveCount(2, { timeout: 15_000 });
  await expect(page).toHaveURL(/\/collections\/map\?lat=35\.\d+&lng=135\.\d+&zoom=1[3-9]/);
  await map.locator(".leaflet-marker-icon").first().click();
  await expect(page).toHaveURL(/\/assets\/[^/?]+$/);
  const opened = page.url().split("/").pop();
  expect(points!.filter((p) => p.original_filename.startsWith("kyoto")).map((p) => p.asset_id)).toContain(opened);

  // The viewer's info: the place row, the OCR section (none stored here), and
  // View EXIF, which lists the original's fields with its GPS among them.
  await page.getByRole("button", { name: "Toggle asset information", exact: true }).click();
  await expect(page.getByText("Place", { exact: true })).toBeVisible();
  await expect(page.getByRole("group", { name: "OCR Text Recognition" })).toBeVisible();
  await page.getByRole("button", { name: "View EXIF", exact: true }).click();
  const exif = page.getByRole("dialog", { name: "EXIF Metadata" });
  await expect(exif).toBeVisible();
  await expect(exif.getByRole("list", { name: "EXIF Metadata" }).getByRole("listitem").filter({ hasText: /GPSLatitude/ }).first()).toBeVisible();
  await exif.getByRole("button", { name: "Close", exact: true }).click();

  // More actions: Retry Processing posts the chosen stage; Add to album adds
  // the photo to a picked album, as the Server then lists.
  const more = page.getByRole("button", { name: "More actions", exact: true });
  await more.click();
  await page.getByRole("menuitem", { name: "Retry Processing", exact: true }).click();
  const retry = page.getByRole("dialog", { name: "Retry Processing Tasks" });
  await retry.getByRole("checkbox", { name: "Thumbnail Generation", exact: true }).click();
  const reprocessed = page.waitForResponse((r) => new URL(r.url()).pathname === `/api/v1/assets/${opened}/reprocess`);
  await retry.getByRole("button", { name: "Submit Retry", exact: true }).click();
  expect((await reprocessed).status()).toBeLessThan(300);
  await expect(page.getByText("Processing retry submitted.", { exact: true })).toBeVisible();
  // The album's cover is the Lisbon photo, so only the menu can add this one.
  const lisbon = points!.find((p) => p.original_filename.startsWith("lisbon"))!.asset_id;
  const album = (await (await request.post("/api/v1/albums", { headers: auth, data: { album_name: `Map probe ${stamp}`, cover_asset_id: lisbon } })).json()) as { album_id: number };
  const before = (await (await request.post("/api/v1/assets/list", { headers: auth, data: { filter: { album_id: album.album_id }, pagination: { limit: 10, offset: 0 } } })).json()) as { items?: { media_item?: { primary_asset?: { asset_id: string } } }[] };
  expect((before.items ?? []).map((item) => item.media_item?.primary_asset?.asset_id)).not.toContain(opened);
  await more.click();
  await page.getByRole("menuitem", { name: "Add to album", exact: true }).click();
  await page.getByRole("dialog", { name: "Add to album" }).getByRole("button", { name: `Map probe ${stamp}`, exact: true }).click();
  await expect
    .poll(async () => {
      const listed = (await (await request.post("/api/v1/assets/list", { headers: auth, data: { filter: { album_id: album.album_id }, pagination: { limit: 10, offset: 0 } } })).json()) as { items?: { media_item?: { primary_asset?: { asset_id: string } } }[] };
      return (listed.items ?? []).map((item) => item.media_item?.primary_asset?.asset_id);
    })
    .toContain(opened);

  // The location filter: Pick on map with a centre and 5 km makes the box
  // around Kyoto; applied, the wall holds the two Kyoto photos, not Lisbon.
  await page.goto("/assets");
  await page.getByRole("button", { name: "Filters", exact: true }).click();
  await page.getByRole("button", { name: "Pick on map", exact: true }).click();
  const picker = page.getByRole("group", { name: "Pick location" });
  await picker.getByRole("textbox", { name: "Center lat", exact: true }).fill("35.0121");
  await picker.getByRole("textbox", { name: "Center lon", exact: true }).fill("135.769");
  await picker.getByRole("textbox", { name: "Radius (km)", exact: true }).fill("5");
  await picker.getByRole("button", { name: "Generate BBox", exact: true }).click();
  await expect(page.getByRole("textbox", { name: "North", exact: true })).not.toHaveValue("");
  await page.getByRole("button", { name: "Apply", exact: true }).click();
  await expect(page).toHaveURL(/bbox=/);
  await expect(page.getByRole("button", { name: /^Photo: kyoto-/ })).toHaveCount(2);
  await expect(page.getByRole("button", { name: /^Photo: lisbon-/ })).toHaveCount(0);

  // Insights against the frozen Server's stats: the three photos of 2025
  // (the year's days summed), and no section failed.
  await page.goto("/collections/utilities/insights");
  const yearsTable = page.getByRole("table", { name: "Years" });
  await expect(yearsTable.getByRole("row").filter({ hasText: "2025" })).toContainText("3");
  await expect(page.getByText("These figures could not be loaded.")).toHaveCount(0);

  // The viewer's Move to Trash confirms over the Server's deletion preview
  // (web/'s AssetDeleteImpact); confirmed, Lisbon leaves the wall.
  await page.goto("/assets");
  await page.getByRole("button", { name: /^Photo: lisbon-/ }).click();
  await page.getByRole("button", { name: "More actions", exact: true }).click();
  await page.getByRole("menuitem", { name: "Move to Trash", exact: true }).click();
  const trash = page.getByRole("alertdialog");
  await expect(trash.getByText(/can be restored for \d+ days/)).toBeVisible();
  await expect(trash.getByRole("list").getByRole("listitem").filter({ hasText: "Files" })).toContainText("1");
  await trash.getByRole("button", { name: "Move to Trash", exact: true }).click();
  await expect(trash).toHaveCount(0);
  await expect(page.getByRole("button", { name: /^Photo: kyoto-/ })).toHaveCount(2);
  await expect(page.getByRole("button", { name: /^Photo: lisbon-/ })).toHaveCount(0);

  // Storage: the Primary Repository's Scan history and Details read the
  // frozen Server (its scans or none, its marker identity), with no failure.
  await page.goto("/settings/storage");
  const actions = page.getByTestId(/^repository-row-/).first().getByRole("button", { name: /^Actions for / });
  await actions.click();
  await page.getByRole("menuitem", { name: "Scan history", exact: true }).click();
  const history = page.getByRole("dialog", { name: "Scan history" });
  await expect(history.getByText(/^(No scans yet\.|Completed|Queued|Reading folders|Checking for missing files)$/).first()).toBeVisible();
  await expect(history.getByText("Scan history could not be loaded.")).toHaveCount(0);
  await history.getByRole("button", { name: "Close", exact: true }).click();
  await expect(history).toHaveCount(0);
  await actions.click();
  await page.getByRole("menuitem", { name: "Details", exact: true }).click();
  const details = page.getByRole("dialog").filter({ hasText: "Where this Repository is measured" });
  await expect(details.getByText("Marker identity", { exact: true })).toBeVisible();
  await expect(details.getByText("Filesystem", { exact: true })).toBeVisible();
  // Taller than the window, the body scrolls and Close stays in reach.
  await expect(details.getByRole("button", { name: "Close", exact: true })).toBeInViewport();
  await page.waitForTimeout(800);
  await page.screenshot({ path: "/tmp/details-dialog.png" });
  await details.getByRole("button", { name: "Close", exact: true }).click();

  // The support bundle is saved as a JSON file (web/ fetched it and saved nothing).
  const bundle = page.waitForEvent("download");
  await page.getByRole("button", { name: "More storage actions", exact: true }).click();
  await page.getByRole("menuitem", { name: "Download support bundle", exact: true }).click();
  const saved = await bundle;
  expect(saved.suggestedFilename()).toMatch(/^lumilio-support-bundle-\d{4}-\d{2}-\d{2}\.json$/);
  expect(await saved.failure()).toBeNull();
  const text = await (await import("node:fs/promises")).readFile((await saved.path())!, "utf8");
  expect(() => JSON.parse(text)).not.toThrow();

  // Lumen Intelligence on the frozen Server: the foot states a true sentence
  // from its coverage of the two photos left (whether or not a Lumen node is
  // discoverable on this network), and the map says it is not available.
  await page.getByRole("link", { name: "Lumen Intelligence", exact: true }).click();
  await expect(page).toHaveURL(/\/lumen$/);
  await expect(page.getByText(/^(No Lumen node is connected\. Everything else works without one\.|Lumen is reading\. \d+ of 2 assets are understood\.|\d+ of 2 assets are understood\.|All 2 assets are understood\.)$/)).toBeVisible();
  await expect(page.getByRole("region", { name: "Understood" }).getByText(/^\d+ of 2$/).first()).toBeVisible();
  await expect(page.getByRole("img", { name: "Map of meaning. It is not available yet." })).toBeVisible();
  await expect(page.getByText("Coverage could not be read. It is tried again every few seconds.")).toHaveCount(0);
});
