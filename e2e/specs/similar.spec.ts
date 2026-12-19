// The Lumen fixture (tools/fakelumen) embeds the images: the viewer's Similar
// rail lists the photos the Server finds similar to the open one; a hit opens
// in the viewer with the similar query kept, and See all opens the similar
// wall (`?similar=`), which searches by that asset. Search by image posts a
// picked picture and shows what the Server finds.
import { expect, test } from "../fixtures/test";
import { LoginPage } from "../pages/login.page";
import { t } from "../support/i18n";

test("@library Similar lists the photos like this one; a hit and See all open the similar search", async ({ page, browser, request, workspace }) => {
  test.setTimeout(180_000);
  const auth = { authorization: `Bearer ${workspace.token}` };
  const painter = await browser.newPage();
  const pictures: Buffer[] = [];
  await painter.setViewportSize({ width: 320, height: 240 });
  const ids: string[] = [];
  const stamp = Date.now();
  for (const colour of ["#c0392b", "#2471a3", "#229954"]) {
    await painter.setContent(`<body style="margin:0;background:${colour}"></body>`);
    const picture = await painter.screenshot({ type: "jpeg", quality: 90 });
    pictures.push(picture);
    const upload = await request.post("/api/v1/assets", {
      headers: auth,
      multipart: { repository_id: workspace.repositoryId, file: { name: `similar-${colour.slice(1)}-${stamp}.jpg`, mimeType: "image/jpeg", buffer: picture } },
    });
    expect(upload.ok(), await upload.text()).toBe(true);
    const receipt = ((await upload.json()) as { receipt_id: string }).receipt_id;
    await expect
      .poll(async () => {
        const ops = ((await (await request.get(`/api/v1/assets/batch/operations?receipt_ids=${receipt}`, { headers: auth })).json()) as { operations?: { terminal: boolean; success: boolean }[] }).operations ?? [];
        return ops[0]?.terminal && ops[0]?.success;
      }, { timeout: 60_000 })
      .toBe(true);
  }
  await painter.close();
  // The asset ids, by filename (the batch receipt does not carry them).
  for (const colour of ["c0392b", "2471a3", "229954"]) {
    const listed = await request.post("/api/v1/assets/list", {
      headers: auth,
      data: { query: `similar-${colour}-${stamp}.jpg`, search_type: "filename", filter: { repository_id: workspace.repositoryId }, pagination: { limit: 5, offset: 0 }, stack_mode: "expanded" },
    });
    const body = (await listed.json()) as { items?: { media_item?: { primary_asset?: { asset_id: string } } }[] };
    ids.push(body.items![0]!.media_item!.primary_asset!.asset_id);
  }
  // The embeddings land after import: wait until the Server finds a neighbour.
  let hits: string[] = [];
  await expect
    .poll(async () => {
      const response = await request.post("/api/v1/assets/search", { headers: auth, data: { pagination: { limit: 8, offset: 0 }, top_results_limit: 8, similar_to_asset_id: ids[0] } });
      const body = (await response.json()) as { result_items?: { media_item?: { primary_asset?: { asset_id: string } } }[] };
      hits = (body.result_items ?? []).map((item) => item.media_item?.primary_asset?.asset_id ?? "").filter((id) => id && id !== ids[0]);
      return hits.length;
    }, { timeout: 120_000, intervals: [2000] })
    .toBeGreaterThan(0);

  await new LoginPage(page).signIn(workspace.username, workspace.password);
  // Similar is in the viewer's More actions.
  const openSimilar = async () => {
    await page
      .getByRole("region", { name: t("assets.viewer.label") })
      .getByRole("button", { name: t("assets.assetsPageHeader.moreActions"), exact: true })
      .click();
    await page.getByRole("menuitem", { name: t("assets.mediaViewer.similar"), exact: true }).click();
  };
  await page.goto(`/assets/${ids[0]}`);
  await openSimilar();
  const rail = page.getByRole("complementary", { name: t("assets.mediaViewer.similar") });
  await expect(rail.getByRole("button")).not.toHaveCount(0);
  const railHits = await rail.getByRole("button").evaluateAll((buttons) => buttons.map((button) => button.getAttribute("aria-label")).filter((label) => label && label !== "Close"));
  expect(railHits.length).toBeGreaterThan(0);
  await rail.getByRole("button", { name: railHits[0]!, exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`/assets/[0-9a-f-]{36}\\?similar=${ids[0]}$`));
  await page.goto(`/assets/${ids[0]}`);
  await openSimilar();
  // The wall searches by the asset (the request body is a stream Playwright
  // cannot read, so the request and the results are checked). The Lumen
  // fixture embeds every image alike, so the hits may be any of the stack's
  // photos.
  const searched = page.waitForRequest((r) => new URL(r.url()).pathname === "/api/v1/assets/search" && r.method() === "POST");
  await page.getByRole("complementary", { name: t("assets.mediaViewer.similar") }).getByRole("link", { name: t("assets.mediaViewer.similarSeeAll"), exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`/assets\\?similar=${ids[0]}$`));
  await searched;
  await expect(page.getByRole("button", { name: /^Photo: / }).first()).toBeVisible({ timeout: 30_000 });

  // Search by image: a picked picture is posted to /assets/search/by-image;
  // its chip names it, and removing the chip returns to the wall.
  await page.goto("/assets");
  const chooser = page.waitForEvent("filechooser");
  await page.getByRole("button", { name: t("assets.searchByImage.entry"), exact: true }).click();
  const byImage = page.waitForRequest((r) => new URL(r.url()).pathname === "/api/v1/assets/search/by-image" && r.method() === "POST");
  await (await chooser).setFiles({ name: "query.jpg", mimeType: "image/jpeg", buffer: pictures[0]! });
  const answered = await (await byImage).response();
  expect(answered?.status()).toBe(200);
  const chip = page.getByRole("button", { name: t("assets.assetsPageHeader.activeFilters.removeQuery", { query: "query.jpg" }), exact: true });
  await expect(chip).toBeVisible();
  await expect(page.getByRole("button", { name: /^Photo: / }).first()).toBeVisible({ timeout: 30_000 });
  const listed = page.waitForRequest((r) => new URL(r.url()).pathname === "/api/v1/assets/list");
  await chip.click();
  await listed;
  await expect(chip).toHaveCount(0);
});
