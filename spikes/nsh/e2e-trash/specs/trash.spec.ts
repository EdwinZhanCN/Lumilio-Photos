// Ported from web/e2e/specs/trash.spec.ts for frontend/. The flow, the UI
// steps (web/'s selectAsset and runBulkAction helpers, unchanged) and every
// file and catalog check are the frozen test's. Changes, for the probe stack
// (one frozen Server under Podman, no Compose workspace):
// - the photo is uploaded through the API into the Primary Repository (a
//   screenshot JPEG) instead of a scanned fixture, and the Repository's scope
//   option is "Primary Repository";
// - files are checked with `podman exec` in the probe's container instead of
//   `docker compose exec`, and the original's path is found in the Repository.
import { execFileSync } from "node:child_process";
import { expect, test } from "../fixtures/test";
import { GalleryPage } from "../pages/gallery.page";
import { LoginPage } from "../pages/login.page";
import { runBulkAction, selectAsset } from "../support/assetActions";
import { t } from "../support/i18n";

const container = (...command: string[]): string =>
  execFileSync("podman", ["exec", process.env.PROBE_CONTAINER!, ...command], { encoding: "utf8" }).trim();

test("@smoke Trash restores album membership and permanently deletes the file", async ({ page, browser, request, workspace }) => {
  test.setTimeout(300_000);
  await page.setViewportSize({ width: 1440, height: 1000 });
  const login = await request.post("/api/v1/auth/login", { data: { username: workspace.username, password: workspace.password } });
  const token = ((await login.json()) as { token: string }).token;
  const auth = { authorization: `Bearer ${token}` };
  const api = async <T>(path: string, init: { method?: string; data?: unknown } = {}): Promise<T> => {
    const response = await request.fetch(path, { method: init.method ?? "GET", headers: auth, data: init.data });
    expect(response.ok(), `${path}: ${await response.text()}`).toBe(true);
    return (await response.json()) as T;
  };

  const targets = await api<{ targets?: { id?: string; role?: string }[] }>("/api/v1/storage/targets");
  const repositoryId = targets.targets?.find((target) => target.role === "primary")?.id;
  expect(repositoryId).toBeTruthy();
  const diagnostics = await api<{ items?: { target_type?: string; target_id?: string; path?: string }[] }>("/api/v1/storage/diagnostics");
  const repositoryPath = diagnostics.items?.find((item) => item.target_type === "repository" && item.target_id === repositoryId)?.path;
  expect(repositoryPath).toBeTruthy();

  const scanFilename = `trash-probe-${Date.now()}.jpg`;
  const painter = await browser.newPage();
  await painter.setContent(`<body style="margin:0;background:#3a6"><p>${scanFilename}</p></body>`);
  const buffer = await painter.screenshot({ type: "jpeg" });
  await painter.close();
  const upload = await request.post("/api/v1/assets", { headers: auth, multipart: { file: { name: scanFilename, mimeType: "image/jpeg", buffer } } });
  expect(upload.ok(), await upload.text()).toBe(true);

  const list = (state: "active" | "trashed") =>
    api<{ items?: { media_item?: { primary_asset?: { asset_id?: string } } }[] }>("/api/v1/assets/list", {
      method: "POST",
      data: {
        query: scanFilename,
        search_type: "filename",
        filter: { repository_id: repositoryId, lifecycle_state: state },
        pagination: { limit: 10, offset: 0 },
        stack_mode: "expanded",
      },
    });
  let assetId: string | undefined;
  await expect(async () => {
    const assets = await list("active");
    expect(assets.items).toHaveLength(1);
    assetId = assets.items?.[0].media_item?.primary_asset?.asset_id;
    expect(assetId).toBeTruthy();
  }).toPass({ timeout: 90_000 });

  const original = container("find", repositoryPath!, "-name", scanFilename, "-not", "-path", "*/.lumilio/*");
  expect(original).toBeTruthy();
  const trashDirectory = `${repositoryPath}/.lumilio/trash/files`;
  const checksum = container("sha256sum", original).split(" ")[0];
  const trashFiles = () => container("find", trashDirectory, "-type", "f").split("\n").filter(Boolean);

  const album = await api<{ album_id: number }>("/api/v1/albums", { method: "POST", data: { album_name: `Trash ${workspace.username}` } });
  expect(album.album_id).toBeTruthy();
  await api(`/api/v1/albums/${album.album_id}/assets/${assetId}`, { method: "POST", data: {} });
  const albumMembers = () => api<{ assets?: { asset_id?: string }[] }>(`/api/v1/albums/${album.album_id}/assets`);
  expect((await albumMembers()).assets?.map((asset) => asset.asset_id)).toEqual([assetId]);

  await new LoginPage(page).signIn(workspace.username, workspace.password);
  const deleteFromGallery = async () => {
    await new GalleryPage(page).scopeTo(t("productTerms.primaryRepository"));
    await selectAsset(page, scanFilename);
    // Moving to Trash is reversible: it runs at once and the toast offers Undo.
    await runBulkAction(page, "assets.assetsPageHeader.actions.deleteSelected", "/api/v1/assets/trash", { menu: true });
    container("test", "!", "-e", original);
    expect((await list("active")).items ?? []).toHaveLength(0);
    expect((await list("trashed")).items?.[0].media_item?.primary_asset?.asset_id).toBe(assetId);
    const files = trashFiles();
    expect(files).toHaveLength(1);
    expect(container("sha256sum", files[0]).split(" ")[0]).toBe(checksum);
    return files[0];
  };
  const firstTrashPath = await deleteFromGallery();
  await page.goto(`/storage/${repositoryId}/trash`);
  await selectAsset(page, scanFilename);
  await runBulkAction(page, "assets.trash.bulkActions.restore.label_one", "/api/v1/assets/restore");
  expect(container("sha256sum", original).split(" ")[0]).toBe(checksum);
  container("test", "!", "-e", firstTrashPath);
  expect((await list("active")).items?.[0].media_item?.primary_asset?.asset_id).toBe(assetId);
  expect((await albumMembers()).assets?.map((asset) => asset.asset_id)).toEqual([assetId]);
  await page.goto(`/collections/${album.album_id}`);
  await expect(page.getByRole("button", { name: new RegExp(scanFilename, "i") })).toBeVisible();

  const finalTrashPath = await deleteFromGallery();
  await page.goto(`/storage/${repositoryId}/trash`);
  await selectAsset(page, scanFilename);
  await runBulkAction(page, "assets.lifecycle.deletePermanently", "/api/v1/assets/delete-permanently", {
    confirmKey: "assets.lifecycle.deletePermanently",
  });
  container("test", "!", "-e", original);
  container("test", "!", "-e", finalTrashPath);
  expect(trashFiles()).toHaveLength(0);
  expect((await list("trashed")).items ?? []).toHaveLength(0);
  expect((await albumMembers()).assets ?? []).toHaveLength(0);
  const missing = await request.get(`/api/v1/assets/${assetId}`, { headers: auth });
  expect(missing.status()).toBe(404);
  await expect(page.getByRole("button", { name: new RegExp(scanFilename, "i") })).toHaveCount(0);
});
