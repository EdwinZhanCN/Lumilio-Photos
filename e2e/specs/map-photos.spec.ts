// Photos with GPS (EXIF written by support/exif.ts) show on the Map as photo
// markers. Opened at a URL viewport (lat, lng, zoom) over two nearby photos,
// the map draws a cluster marker with its count; pressing it selects the two
// photos, Zoom to fits the map to them (the viewport stays in the URL), and
// pressing one in the panel opens it. The opened photo's info shows its place, OCR section and EXIF, and its
// More actions retry processing and add it to an album. The location filter
// keeps the photos inside a picked box. Insights counts them by year. Move to
// Trash shows the deletion preview, then trashes one. Storage's Scan history
// and Details read the workspace's Repository, the support bundle downloads,
// and Lumi Intelligence reports its coverage.
import { readFile } from "node:fs/promises";
import { expect, test } from "../fixtures/test";
import { LoginPage } from "../pages/login.page";
import { withExif } from "../support/exif";
import { t } from "../support/i18n";

const shots = [
  { name: "kyoto-a", colour: "#c0392b", latitude: 35.0116, longitude: 135.7681 },
  { name: "kyoto-b", colour: "#2471a3", latitude: 35.0127, longitude: 135.7702 },
  { name: "lisbon", colour: "#229954", latitude: 38.7223, longitude: -9.1393 },
];

test("@library located photos show as clustered photo markers that open the photo", async ({ page, browser, request, workspace }) => {
  test.setTimeout(300_000);
  const { username, password, token } = workspace;
  const auth = { authorization: `Bearer ${token}` };
  const painter = await browser.newPage();
  await painter.setViewportSize({ width: 300, height: 200 });
  const stamp = Date.now();
  for (const shot of shots) {
    await painter.setContent(`<body style="margin:0;background:${shot.colour}"></body>`);
    const jpeg = withExif(await painter.screenshot({ type: "jpeg", quality: 90 }), { taken: "2025:04:01 10:00:00", latitude: shot.latitude, longitude: shot.longitude });
    const upload = await request.post("/api/v1/assets", { headers: auth, multipart: { repository_id: workspace.repositoryId, file: { name: `${shot.name}-${stamp}.jpg`, mimeType: "image/jpeg", buffer: jpeg } } });
    expect(upload.ok(), await upload.text()).toBe(true);
  }
  await painter.close();
  type Points = { points?: { asset_id: string; original_filename: string }[] };
  let points: Points["points"] = [];
  await expect
    .poll(async () => {
      points = (((await (await request.get(`/api/v1/assets/map-points?limit=1000&west=-180&south=-90&east=180&north=90&repository_id=${workspace.repositoryId}`, { headers: auth })).json()) as Points).points ?? []).filter((point) => point.original_filename.endsWith(`-${stamp}.jpg`));
      return points.length;
    }, { timeout: 120_000, intervals: [1000, 2000] })
    .toBe(3);

  await new LoginPage(page).signIn(username, password);
  await page.goto("/collections/map?lat=35.0121&lng=135.7690&zoom=12");
  // Pages with a Repository scope show only the workspace's Repository, whose
  // photos are this test's.
  const chooseScope = async () => {
    await page.getByRole("combobox", { name: t("collections.scope.label") }).click();
    const option = page.getByRole("option", { name: workspace.repositoryName });
    await option.click();
    // The open list holds a browser history entry too: it leaves before the
    // next full navigation, which it would otherwise abort.
    await expect(option).toHaveCount(0);
  };
  await chooseScope();
  // The cluster marker is named by its count; pressing it selects its photos,
  // which the panel lists, and Zoom to fits the map to them.
  const map = page.getByTestId("places-map");
  const cluster = map.getByRole("button", { name: t("assets.map.markerLabel.other", { count: 2 }), exact: true });
  await expect(cluster).toBeVisible({ timeout: 30_000 });
  await cluster.click();
  await expect(page.getByRole("heading", { name: t("collections.places.panel.selectedTitle") })).toBeVisible();
  const kyoto = page.getByRole("link", { name: new RegExp(`^kyoto-[ab]-${stamp}\\.jpg$`) });
  await expect(kyoto).toHaveCount(2);
  await page.getByRole("button", { name: t("collections.places.panel.zoomTo"), exact: true }).click();
  await expect(page).toHaveURL(/\/collections\/map\?lat=35\.\d+&lng=135\.\d+&zoom=1[3-9]/);
  await kyoto.first().click();
  await expect(page).toHaveURL(/\/assets\/[^/?]+$/);
  const opened = page.url().split("/").pop();
  expect(points!.filter((p) => p.original_filename.startsWith("kyoto")).map((p) => p.asset_id)).toContain(opened);

  // The viewer's info: the place row, the OCR section (none stored here), and
  // View EXIF, which lists the original's fields with its GPS among them.
  const viewer = page.getByRole("region", { name: t("assets.viewer.label") });
  await expect(viewer.getByText(/^\d+ of \d+$/).filter({ visible: true })).toBeVisible();
  await viewer.getByRole("button", { name: t("assets.mediaViewer.toggleInfo"), exact: true }).click();
  await expect(page.getByText(t("assets.info.place"), { exact: true }).filter({ visible: true })).toBeVisible();
  await expect(page.getByRole("group", { name: t("assets.ocr.title") })).toBeVisible();
  await page.getByRole("button", { name: t("assets.basicInfo.viewExif"), exact: true }).click();
  const exif = page.getByRole("dialog", { name: t("studio.exif.title") });
  await expect(exif).toBeVisible();
  await expect(exif.getByRole("list", { name: t("studio.exif.title") }).getByRole("listitem").filter({ hasText: /GPSLatitude/ }).first()).toBeVisible();
  await exif.getByRole("button", { name: t("common.close"), exact: true }).first().click();

  // More actions: Retry Processing posts the chosen stage; Add to album adds
  // the photo to a picked album, as the Server then lists.
  const more = page.getByRole("button", { name: t("assets.assetsPageHeader.moreActions"), exact: true });
  await more.click();
  await page.getByRole("menuitem", { name: t("exportModal.retryProcessing"), exact: true }).click();
  const retry = page.getByRole("dialog", { name: t("exportModal.retryTitle") });
  await retry.getByRole("checkbox", { name: t("exportModal.retryTasks.derivatives.label"), exact: true }).click();
  const reprocessed = page.waitForResponse((r) => new URL(r.url()).pathname === `/api/v1/assets/${opened}/reprocess`);
  await retry.getByRole("button", { name: t("exportModal.submitRetry"), exact: true }).click();
  expect((await reprocessed).status()).toBeLessThan(300);
  await expect(page.getByText(t("exportModal.retrySubmitted"), { exact: true })).toBeVisible();
  // The album's cover is the Lisbon photo, so only the menu can add this one.
  const lisbon = points!.find((p) => p.original_filename.startsWith("lisbon"))!.asset_id;
  const album = (await (await request.post("/api/v1/albums", { headers: auth, data: { album_name: `Map ${stamp}`, cover_asset_id: lisbon } })).json()) as { album_id: number };
  const before = (await (await request.post("/api/v1/assets/list", { headers: auth, data: { filter: { album_id: album.album_id }, pagination: { limit: 10, offset: 0 } } })).json()) as { items?: { media_item?: { primary_asset?: { asset_id: string } } }[] };
  expect((before.items ?? []).map((item) => item.media_item?.primary_asset?.asset_id)).not.toContain(opened);
  await more.click();
  await page.getByRole("menuitem", { name: t("exportModal.addToAlbum"), exact: true }).click();
  // Each album is a row named by the album, with its own Add.
  const addToAlbum = page.getByRole("dialog", { name: t("assets.assetsPageHeader.addToAlbumModal.title") });
  await addToAlbum
    .getByRole("listitem")
    .filter({ hasText: `Map ${stamp}` })
    .getByRole("button", { name: t("assets.viewer.addToAlbum"), exact: true })
    .click();
  // Added, the dialog closes. It leaves the page (and the browser history it
  // came in with) before the next full navigation, which it would otherwise
  // abort.
  await expect(addToAlbum).toHaveCount(0);
  await expect
    .poll(async () => {
      const listed = (await (await request.post("/api/v1/assets/list", { headers: auth, data: { filter: { album_id: album.album_id }, pagination: { limit: 10, offset: 0 } } })).json()) as { items?: { media_item?: { primary_asset?: { asset_id: string } } }[] };
      return (listed.items ?? []).map((item) => item.media_item?.primary_asset?.asset_id);
    })
    .toContain(opened);

  // The location filter: Pick on map with a centre and 5 km makes the box
  // around Kyoto; applied, the wall holds the two Kyoto photos, not Lisbon.
  await page.goto("/assets");
  await page.getByRole("button", { name: t("assets.filterTool.main.filters_header"), exact: true }).click();
  await page.getByRole("button", { name: t("assets.filterTool.locationSection.pick_on_map"), exact: true }).click();
  const picker = page.getByRole("group", { name: t("assets.filterTool.locationSection.modal_title") });
  await picker.getByRole("textbox", { name: t("assets.filterTool.locationSection.center_lat"), exact: true }).fill("35.0121");
  await picker.getByRole("textbox", { name: t("assets.filterTool.locationSection.center_lon"), exact: true }).fill("135.769");
  await picker.getByRole("textbox", { name: t("assets.filterTool.locationSection.radius_km"), exact: true }).fill("5");
  await picker.getByRole("button", { name: t("assets.filterTool.locationSection.generate_bbox"), exact: true }).click();
  await expect(page.getByRole("textbox", { name: t("assets.filterTool.locationSection.north_placeholder"), exact: true })).not.toHaveValue("");
  await page.getByRole("button", { name: t("assets.filterTool.main.apply_button"), exact: true }).click();
  await expect(page).toHaveURL(/bbox=/);
  await expect(page.getByRole("button", { name: /^Photo: kyoto-/ })).toHaveCount(2);
  await expect(page.getByRole("button", { name: /^Photo: lisbon-/ })).toHaveCount(0);

  // Insights from the Server's stats: the three photos of 2025
  // (the year's days summed), and no section failed.
  await page.goto("/collections/utilities/insights");
  await chooseScope();
  const yearsTable = page.getByRole("table", { name: t("collections.insights.years.title") });
  await expect(yearsTable.getByRole("row").filter({ hasText: "2025" })).toContainText("3");
  await expect(page.getByText(t("collections.insights.loadError"))).toHaveCount(0);

  // The viewer's Move to Trash confirms over the Server's deletion preview;
  // confirmed, Lisbon leaves the wall.
  await page.goto("/assets");
  await page.getByRole("button", { name: /^Photo: lisbon-/ }).click();
  await page.getByRole("button", { name: t("assets.assetsPageHeader.moreActions"), exact: true }).click();
  await page.getByRole("menuitem", { name: t("delete.confirm"), exact: true }).click();
  const trash = page.getByRole("alertdialog");
  await expect(trash.getByText(/can be restored for \d+ days/)).toBeVisible();
  await expect(trash.getByRole("list").getByRole("listitem").filter({ hasText: t("assets.lifecycle.impactFiles") })).toContainText("1");
  await trash.getByRole("button", { name: t("delete.confirm"), exact: true }).click();
  await expect(trash).toHaveCount(0);
  await expect(page.getByRole("button", { name: /^Photo: kyoto-/ })).toHaveCount(2);
  await expect(page.getByRole("button", { name: /^Photo: lisbon-/ })).toHaveCount(0);

  // Storage: the workspace Repository's Scan history and Details read the
  // Server (its scans or none, its marker identity), with no failure.
  await page.goto("/settings/storage");
  const actions = page.getByTestId(`repository-row-${workspace.repositoryId}`).getByRole("button", { name: /^Actions for / });
  await actions.click();
  await page.getByRole("menuitem", { name: t("storagePanel.action.verificationHistory"), exact: true }).click();
  const history = page.getByRole("dialog", { name: t("storagePanel.action.verificationHistory") });
  await expect(history.getByText(/^(No scans yet\.|Completed|Queued|Reading folders|Checking for missing files)$/).filter({ visible: true }).first()).toBeVisible();
  await expect(history.getByText(t("storagePanel.verificationHistory.loadFailed"))).toHaveCount(0);
  await history.getByRole("button", { name: t("common.close"), exact: true }).first().click();
  await expect(history).toHaveCount(0);
  await actions.click();
  await page.getByRole("menuitem", { name: t("storagePanel.action.details"), exact: true }).click();
  const details = page.getByRole("dialog").filter({ hasText: "Where this Repository is measured" });
  await expect(details.getByText(t("storagePanel.technical.marker"), { exact: true })).toBeVisible();
  await expect(details.getByText(t("storagePanel.inspector.filesystem"), { exact: true })).toBeVisible();
  // Taller than the window, the body scrolls and Close stays in reach.
  // The dialog's footer Close (after the header's) stays in reach.
  await expect(details.getByRole("button", { name: t("common.close"), exact: true }).last()).toBeInViewport();
  await details.getByRole("button", { name: t("common.close"), exact: true }).first().click();

  // The support bundle is saved as a JSON file.
  const bundle = page.waitForEvent("download");
  await page.getByRole("button", { name: t("storagePanel.moreActions"), exact: true }).click();
  await page.getByRole("menuitem", { name: t("storagePanel.action.supportBundle"), exact: true }).click();
  const saved = await bundle;
  expect(saved.suggestedFilename()).toMatch(/^lumilio-support-bundle-\d{4}-\d{2}-\d{2}\.json$/);
  expect(await saved.failure()).toBeNull();
  const text = await readFile((await saved.path())!, "utf8");
  expect(() => JSON.parse(text)).not.toThrow();

  // Lumi Intelligence: the foot states a true sentence from the instance's
  // coverage (whether or not a Lumi node is connected; every Repository
  // counts, so the totals are the stack's). Whether there is a map yet depends
  // on what has been read of this user's (lumen-map.spec.ts waits for one).
  await page.getByRole("link", { name: t("shell.nav.lumen"), exact: true }).click();
  await expect(page).toHaveURL(/\/lumen$/);
  await expect(page.getByText(/^(No Lumi node is connected\. Everything else works without one\.|Lumi is reading\. \d+ of \d+ assets are understood\.|\d+ of \d+ assets are understood\.|All \d+ assets are understood\.)$/).filter({ visible: true })).toBeVisible();
  await expect(page.getByRole("region", { name: t("monitor.lumen.coverage.label") }).getByText(/^\d+ of \d+$/).filter({ visible: true }).first()).toBeVisible();
  await expect(page.getByRole("img", { name: new RegExp(`^(${t("monitor.lumen.map.label")}|${t("monitor.lumen.map.labelUnavailable")})$`) })).toBeVisible();
  await expect(page.getByText(t("monitor.lumen.coverage.error"))).toHaveCount(0);
});
