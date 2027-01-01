// The Lumen fixture (tools/fakelumen) reads the image, the Server puts it on
// its owner's map of meaning, and Lumi Intelligence draws the map: the only
// asset of a new owner sits in the middle, where Enter or a press opens it.
import { expect, test } from "../fixtures/test";
import { LoginPage } from "../pages/login.page";
import { t } from "../support/i18n";

test("@library an asset that Lumi has read sits on the map of meaning and opens from it", async ({ page, request, workspace }) => {
  test.setTimeout(180_000);
  const auth = { authorization: `Bearer ${workspace.token}` };
  const name = `meaning-${Date.now()}.jpg`;
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.setContent(`<body style="margin:0;background:#16a085"></body>`);
  const picture = await page.screenshot({ type: "jpeg", quality: 90 });
  const upload = await request.post("/api/v1/assets", {
    headers: auth,
    multipart: { repository_id: workspace.repositoryId, file: { name, mimeType: "image/jpeg", buffer: picture } },
  });
  expect(upload.ok(), await upload.text()).toBe(true);
  await expect
    .poll(async () => ((await (await request.get("/api/v1/lumen/map", { headers: auth })).json()) as { assets: { ids: string[] } }).assets.ids.length, { timeout: 120_000, intervals: [2000] })
    .toBe(1);

  await new LoginPage(page).signIn(workspace.username, workspace.password);
  // The map asks for its small pictures as sheets, here one of a single asset.
  const sheet = page.waitForResponse((response) => response.url().includes("/api/v1/assets/thumbnail-sheet"));
  await page.goto("/lumen");
  expect((await sheet).headers()["content-type"]).toBe("image/webp");
  const map = page.getByRole("img", { name: t("monitor.lumen.map.label") });
  const asset = page.getByRole("complementary", { name });
  // The map draws the asset a moment after it is there.
  await expect(async () => {
    await map.press("Enter");
    await expect(asset).toBeVisible({ timeout: 2000 });
  }).toPass();
  await page.getByRole("button", { name: t("monitor.lumen.asset.back"), exact: true }).click();
  await expect(page.getByRole("complementary", { name: t("monitor.lumen.panel.label") })).toBeVisible();
  await map.click();
  await expect(asset).toBeVisible();
});
