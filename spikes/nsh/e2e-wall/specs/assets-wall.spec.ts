// frontend/'s Assets wall against the frozen Server (Phase 3, new): photos
// uploaded through the API appear on the wall under their month, by name, and
// their thumbnails load through the media token. The JPEGs are screenshots of
// coloured pages, so the probe needs no media files.
import { expect, test } from "../fixtures/test";
import { LoginPage } from "../pages/login.page";

const shapes = [
  { name: "wall-landscape", width: 900, height: 600, colour: "#c0392b" },
  { name: "wall-portrait", width: 400, height: 600, colour: "#2471a3" },
  { name: "wall-square", width: 500, height: 500, colour: "#229954" },
];

test("uploaded photos appear on the wall with their thumbnails", async ({ page, browser, request, workspace }) => {
  test.setTimeout(150_000);
  const login = await request.post("/api/v1/auth/login", { data: { username: workspace.username, password: workspace.password } });
  expect(login.ok(), await login.text()).toBe(true);
  const { token } = (await login.json()) as { token: string };

  const painter = await browser.newPage();
  const receipts: string[] = [];
  const stamp = Date.now();
  for (const shape of shapes) {
    await painter.setViewportSize({ width: shape.width, height: shape.height });
    await painter.setContent(`<body style="margin:0;background:${shape.colour}"></body>`);
    const buffer = await painter.screenshot({ type: "jpeg", quality: 90 });
    const response = await request.post("/api/v1/assets", {
      headers: { authorization: `Bearer ${token}` },
      multipart: { file: { name: `${shape.name}-${stamp}.jpg`, mimeType: "image/jpeg", buffer } },
    });
    expect(response.ok(), await response.text()).toBe(true);
    receipts.push(((await response.json()) as { receipt_id: string }).receipt_id);
  }
  await painter.close();
  await expect
    .poll(
      async () => {
        const status = await request.get(`/api/v1/assets/batch/operations?receipt_ids=${receipts.join(",")}`, { headers: { authorization: `Bearer ${token}` } });
        const operations = ((await status.json()) as { operations?: { terminal: boolean; success: boolean }[] }).operations ?? [];
        return operations.length === receipts.length && operations.every((operation) => operation.terminal && operation.success);
      },
      { timeout: 120_000, intervals: [500, 1_000, 2_000] },
    )
    .toBe(true);

  const listed = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/v1/assets/list");
  await new LoginPage(page).signIn(workspace.username, workspace.password);
  expect((await listed).ok()).toBe(true);

  for (const shape of shapes) {
    const tile = page.getByRole("button", { name: `Photo: ${shape.name}-${stamp}.jpg` });
    await expect(tile).toBeVisible({ timeout: 30_000 });
    // The tile keeps the photo's shape (justified rows): width / height within 2 %.
    const box = (await tile.boundingBox())!;
    expect(Math.abs(box.width / box.height - shape.width / shape.height)).toBeLessThan(0.02 * (shape.width / shape.height) + 0.02);
  }
  // Every thumbnail decoded: the wall holds as many loaded images as photos.
  await expect
    .poll(() => page.evaluate(() => [...document.images].filter((image) => image.src.includes("/thumbnail?size=small&mt=") && image.complete && image.naturalWidth > 0).length))
    .toBeGreaterThanOrEqual(shapes.length);
  // Freshly uploaded screenshots carry no capture date: they group by upload
  // time, which is today.
  await expect(page.getByText(/^(Today|This Week|This Month)$|^\w+ \d{4}$/).first()).toBeVisible();

  // The viewer: a tile opens /assets/:id with the large rendition decoded;
  // the right arrow pages and the URL follows; Escape closes it.
  // The wall's first tile, so the right arrow has a next photo.
  const first = page.getByRole("button", { name: new RegExp(`^Photo: wall-.*-${stamp}\\.jpg$`) }).first();
  await first.click();
  await expect(page).toHaveURL(/\/assets\/[0-9a-f-]{36}$/);
  const opened = page.url();
  await expect
    .poll(() => page.evaluate(() => [...document.images].some((image) => image.src.includes("/thumbnail?size=large&mt=") && image.complete && image.naturalWidth > 0)))
    .toBe(true);
  await expect(page.getByText(/^1 of \d+$/)).toBeVisible();
  // The info panel: the facts of the open photo, and a rating the Server keeps.
  await page.getByRole("button", { name: "Toggle asset information" }).click();
  await expect(page.getByText(/^\d+ × \d+$/)).toBeVisible();
  const rated = page.waitForResponse((r) => r.request().method() === "PUT" && /\/api\/v1\/assets\/[0-9a-f-]+\/rating$/.test(new URL(r.url()).pathname));
  await page.getByRole("button", { name: "3 stars", exact: true }).click();
  expect((await rated).ok()).toBe(true);
  const ratedId = new URL(page.url()).pathname.split("/").pop();
  const detail = await request.get(`/api/v1/assets/${ratedId}`, { headers: { authorization: `Bearer ${token}` } });
  expect(((await detail.json()) as { rating?: number }).rating).toBe(3);
  await page.getByRole("button", { name: "Toggle asset information" }).click();
  await page.keyboard.press("ArrowRight");
  await expect.poll(() => page.url()).not.toBe(opened);
  await expect(page.getByText(/^2 of \d+$/)).toBeVisible();
  await expect(page).toHaveURL(/\/assets\/[0-9a-f-]{36}$/);
  await page.keyboard.press("Escape");
  await expect(page).toHaveURL(/\/assets$/);
  await expect(first).toBeVisible();
  // ⌘K / Ctrl+K focuses the top bar's search (web/'s TopSearch).
  await page.keyboard.press("ControlOrMeta+k");
  await expect(page.getByRole("textbox", { name: "Search assets" })).toBeFocused();
});
