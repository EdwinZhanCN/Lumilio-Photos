import { readFileSync } from "node:fs";
import { expect, test } from "../fixtures/test";
import { GalleryPage } from "../pages/gallery.page";
import { LoginPage } from "../pages/login.page";
import { uploadThroughDialog } from "../pages/upload.page";
import { api } from "../support/api";
import { t } from "../support/i18n";
import type { components } from "../../client/packages/api/src/schema.d.ts";

type Asset = components["schemas"]["AssetDTO"];

// Derived from the generated OpenAPI types rather than hand-written, so a
// browse-contract change breaks the build instead of failing at runtime.
type BrowseResponse = components["schemas"]["QueryAssetsResponseDTO"];

type Album = {
  album_id: number;
  album_name: string;
};

async function findAsset(
  token: string,
  repositoryID: string,
  filename: string,
): Promise<Asset | undefined> {
  const response = await api<BrowseResponse>("/api/v1/assets/list", {
    method: "POST",
    token,
    body: JSON.stringify({
      query: filename,
      search_type: "filename",
      filter: { repository_id: repositoryID },
      pagination: { limit: 20, offset: 0 },
      stack_mode: "expanded",
    }),
  });
  // Browse rows are logical media items; the file lives on the primary asset.
  return response.items
    ?.map((item) => item.media_item?.primary_asset)
    .find(
      (asset): asset is Asset => Boolean(asset?.asset_id) && asset?.original_filename === filename,
    );
}

test("@smoke user completes the compact upload, album, viewer, Trash, and restore journey", async ({
  page,
  workspace,
}) => {
  test.setTimeout(120_000);

  await new LoginPage(page).signIn(workspace.username, workspace.password);
  // Uploaded under the worker's own name so the assertion below cannot be
  // satisfied by another worker's upload of the same source image.
  await uploadThroughDialog(page, workspace.repositoryName, {
    name: workspace.uploadFilename,
    mimeType: "image/jpeg",
    buffer: readFileSync(workspace.uploadSource),
  });

  // Ingestion continues after the accept response, and the gallery query does not
  // refetch on its own, so reload until the asset lands.
  const gallery = new GalleryPage(page);
  await expect(async () => {
    await gallery.scopeTo(workspace.repositoryName);
    await expect(page.getByRole("button", { name: new RegExp(workspace.uploadFilename, "i") })).toBeVisible({
      timeout: 5_000,
    });
  }).toPass({ timeout: 60_000 });

  const asset = await findAsset(workspace.token, workspace.repositoryId, workspace.uploadFilename);
  if (!asset) throw new Error("uploaded asset did not appear through the public browse API");

  // Reuse the same real upload for the rest of the compact product journey;
  // this adds coverage without another ingest/transcode workload.
  const albumName = `E2E Core ${workspace.username}`;
  const album = await api<Album>("/api/v1/albums", {
    method: "POST",
    token: workspace.token,
    body: JSON.stringify({ album_name: albumName }),
  });
  await api(`/api/v1/albums/${album.album_id}/assets/${asset.asset_id}`, {
    method: "POST",
    token: workspace.token,
    body: "{}",
  });

  const albumPath = `/collections/${album.album_id}`;
  await page.goto(albumPath);
  const albumAsset = page.getByRole("button", { name: new RegExp(workspace.uploadFilename, "i") });
  await expect(albumAsset).toBeVisible();
  await albumAsset.click();
  await expect(page).toHaveURL(new RegExp(`${albumPath}/${asset.asset_id}$`));
  // The viewer covers the page, whose header has its own "More actions"; act
  // inside the viewer.
  const viewerActions = page
    .getByRole("region", { name: t("assets.viewer.label") })
    .getByRole("button", { name: t("assets.assetsPageHeader.moreActions"), exact: true });
  await expect(viewerActions).toBeVisible();
  await viewerActions.click();
  await page
    .getByRole("menuitem", {
      name: t("delete.confirm"),
      exact: true,
    })
    .click();
  const deleteResponse = page.waitForResponse(
    (response) =>
      response.request().method() === "DELETE" &&
      new URL(response.url()).pathname === `/api/v1/assets/${asset.asset_id}`,
  );
  await page
    .getByRole("button", {
      name: t("delete.confirm"),
      exact: true,
    })
    .click();
  expect((await deleteResponse).ok()).toBe(true);
  // Moving the open photo to Trash closes the viewer back to the album.
  await expect(page).toHaveURL(new RegExp(`${albumPath}$`));

  await page.goto("/collections/trash");
  const trashedAsset = page.getByRole("button", { name: new RegExp(workspace.uploadFilename, "i") });
  await expect(trashedAsset).toBeVisible();
  await page
    .getByRole("button", {
      name: t("assets.assetsPageHeader.selectionMode.label"),
      exact: true,
    })
    .filter({ visible: true })
    .click();
  await trashedAsset.click();

  // Restoring is reversible, so it runs from the selection bar with no confirmation.
  const restoreResponse = page.waitForResponse(
    (response) =>
      response.request().method() === "POST" &&
      new URL(response.url()).pathname === "/api/v1/assets/restore",
  );
  await page
    .getByRole("button", {
      name: t("assets.trash.bulkActions.restore.label_one", { count: 1 }),
      exact: true,
    })
    .click();
  expect((await restoreResponse).ok()).toBe(true);

  await page.goto(albumPath);
  await expect(page.getByRole("button", { name: new RegExp(workspace.uploadFilename, "i") })).toBeVisible();
});
