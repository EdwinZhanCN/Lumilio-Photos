// Ported from web/e2e/specs/upload.spec.ts for frontend/. The journey and its
// UI steps (web/'s uploadThroughDialog, unchanged) are the frozen test's.
// Changes, for the probe stack: the Primary Repository ("Primary Repository"
// in the pickers) instead of a Compose workspace Repository, a screenshot JPEG
// with a unique name instead of the workspace's source image, and the API
// calls made with a token from a login.
import { expect, test } from "../fixtures/test";
import { GalleryPage } from "../pages/gallery.page";
import { LoginPage } from "../pages/login.page";
import { uploadThroughDialog } from "../pages/upload.page";
import { t } from "../support/i18n";

test("@smoke user completes the compact upload, album, viewer, Trash, and restore journey", async ({ page, browser, request, workspace }) => {
  test.setTimeout(120_000);
  const login = await request.post("/api/v1/auth/login", { data: { username: workspace.username, password: workspace.password } });
  const token = ((await login.json()) as { token: string }).token;
  const auth = { authorization: `Bearer ${token}` };
  const repositoryName = t("productTerms.primaryRepository");
  const uploadFilename = `upload-probe-${Date.now()}.jpg`;
  const painter = await browser.newPage();
  await painter.setContent(`<body style="margin:0;background:#5a3"><p>${uploadFilename}</p></body>`);
  const buffer = await painter.screenshot({ type: "jpeg" });
  await painter.close();

  await new LoginPage(page).signIn(workspace.username, workspace.password);
  await uploadThroughDialog(page, repositoryName, { name: uploadFilename, mimeType: "image/jpeg", buffer });

  // Ingestion continues after the accept response: reload until the asset lands.
  const gallery = new GalleryPage(page);
  await expect(async () => {
    await gallery.scopeTo(repositoryName);
    await expect(page.getByLabel(new RegExp(uploadFilename, "i"))).toBeVisible({ timeout: 5_000 });
  }).toPass({ timeout: 60_000 });

  const listed = await request.post("/api/v1/assets/list", {
    headers: auth,
    data: { query: uploadFilename, search_type: "filename", filter: {}, pagination: { limit: 20, offset: 0 }, stack_mode: "expanded" },
  });
  const asset = ((await listed.json()) as { items?: { media_item?: { primary_asset?: { asset_id?: string; original_filename?: string } } }[] }).items
    ?.map((item) => item.media_item?.primary_asset)
    .find((candidate) => candidate?.original_filename === uploadFilename);
  if (!asset?.asset_id) throw new Error("uploaded asset did not appear through the public browse API");

  const album = (await (await request.post("/api/v1/albums", { headers: auth, data: { album_name: `E2E Core ${workspace.username}` } })).json()) as { album_id: number };
  expect((await request.post(`/api/v1/albums/${album.album_id}/assets/${asset.asset_id}`, { headers: auth, data: {} })).ok()).toBe(true);

  const albumPath = `/collections/${album.album_id}`;
  await page.goto(albumPath);
  const albumAsset = page.getByLabel(new RegExp(uploadFilename, "i"));
  await expect(albumAsset).toBeVisible();
  await albumAsset.click();
  await expect(page).toHaveURL(new RegExp(`${albumPath}/${asset.asset_id}$`));
  const viewerActions = page
    .getByRole("region", { name: t("assets.viewer.label") })
    .getByRole("button", { name: t("assets.assetsPageHeader.moreActions"), exact: true });
  await expect(viewerActions).toBeVisible();
  await viewerActions.click();
  await page.getByRole("menuitem", { name: t("delete.confirm"), exact: true }).click();
  const deleteResponse = page.waitForResponse(
    (response) => response.request().method() === "DELETE" && new URL(response.url()).pathname === `/api/v1/assets/${asset.asset_id}`,
  );
  await page.getByRole("button", { name: t("delete.confirm"), exact: true }).click();
  expect((await deleteResponse).ok()).toBe(true);

  await page.goto("/collections/trash");
  const trashedAsset = page.getByLabel(new RegExp(uploadFilename, "i"));
  await expect(trashedAsset).toBeVisible();
  await page.getByRole("button", { name: t("assets.assetsPageHeader.selectionMode.label"), exact: true }).filter({ visible: true }).click();
  await trashedAsset.click();
  const restoreResponse = page.waitForResponse((response) => response.request().method() === "POST" && new URL(response.url()).pathname === "/api/v1/assets/restore");
  await page.getByRole("button", { name: t("assets.trash.bulkActions.restore.label_one", { count: 1 }), exact: true }).click();
  expect((await restoreResponse).ok()).toBe(true);

  await page.goto(albumPath);
  await expect(page.getByLabel(new RegExp(uploadFilename, "i"))).toBeVisible();
});
