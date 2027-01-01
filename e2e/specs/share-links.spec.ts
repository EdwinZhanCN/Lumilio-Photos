import { readFile } from "node:fs/promises";
import type { Download } from "playwright";
import { expect, test } from "../fixtures/test";
import { GalleryPage } from "../pages/gallery.page";
import { LoginPage } from "../pages/login.page";
import { uploadThroughDialog } from "../pages/upload.page";
import { api, baseURL } from "../support/api";
import { uniqueJpeg } from "../support/assets";
import { t } from "../support/i18n";
import type { components } from "../../client/packages/api/src/schema.d.ts";

type BrowseResponse = components["schemas"]["QueryAssetsResponseDTO"];
type CreatedShare = components["schemas"]["CreateShareLinkResponseDTO"];
type RevokedShare = components["schemas"]["ShareLinkDTO"];
type PublicShare = components["schemas"]["PublicShareMetadataDTO"];
type PublicAssets = components["schemas"]["PublicShareAssetListResponseDTO"];

// Share creation needs a finished ingest and a thumbnail before the recipient
// sees media. The shared E2E host can be a low-power box, so this waits on
// server processing with a deliberately wider bound than UI transitions.
const INGEST_TIMEOUT = 90_000;

async function findAssetID(token: string, repositoryID: string, filename: string) {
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
  return response.items
    ?.map((item) => item.media_item?.primary_asset)
    .find((asset) => asset?.original_filename === filename)?.asset_id;
}

/**
 * The names of the files of a zip archive, read from its central directory
 * (the suite has no zip library): the end record's offset, then each entry's
 * name in order.
 */
function zipEntryNames(zip: Buffer): string[] {
  const end = zip.lastIndexOf(Buffer.from([0x50, 0x4b, 0x05, 0x06]));
  if (end < 0) throw new Error("not a zip archive");
  const count = zip.readUInt16LE(end + 10);
  let at = zip.readUInt32LE(end + 16);
  const names: string[] = [];
  for (let i = 0; i < count; i++) {
    if (zip.readUInt32LE(at) !== 0x02014b50) throw new Error("bad central directory entry");
    const nameLength = zip.readUInt16LE(at + 28);
    const extraLength = zip.readUInt16LE(at + 30);
    const commentLength = zip.readUInt16LE(at + 32);
    names.push(zip.subarray(at + 46, at + 46 + nameLength).toString("utf8"));
    at += 46 + nameLength + extraLength + commentLength;
  }
  return names;
}

/** The bytes a finished browser download saved. */
async function downloaded(download: Download): Promise<Buffer> {
  expect(await download.failure()).toBeNull();
  const path = await download.path();
  if (!path) throw new Error("the download saved no file");
  return readFile(path);
}

/** A WebP file: a RIFF container of WEBP. */
function isWebP(bytes: Buffer): boolean {
  return bytes.subarray(0, 4).toString("latin1") === "RIFF" && bytes.subarray(8, 12).toString("latin1") === "WEBP";
}

/** Status of an unauthenticated request, exactly as a link recipient would send it. */
async function publicStatus(pathname: string) {
  const response = await fetch(`${baseURL}${pathname}`);
  await response.body?.cancel();
  return response.status;
}

test("@smoke owner shares a photo, a logged-out recipient opens it and downloads its web version, and revoke cuts access", async ({
  page,
  browser,
  workspace,
}) => {
  test.setTimeout(240_000);
  const filename = `e2e-share-${workspace.username}.jpg`;
  const title = `E2E Share ${workspace.username}`;

  await new LoginPage(page).signIn(workspace.username, workspace.password);
  await uploadThroughDialog(page, workspace.repositoryName, {
    name: filename,
    mimeType: "image/jpeg",
    buffer: uniqueJpeg(workspace.uploadSource, `lumilio-share:${filename}`),
  });

  let assetID: string | undefined;
  await expect(async () => {
    assetID = await findAssetID(workspace.token, workspace.repositoryId, filename);
    expect(assetID).toBeTruthy();
  }).toPass({ timeout: INGEST_TIMEOUT });
  if (!assetID) throw new Error("uploaded asset did not appear through the browse API");

  // Create through the real gallery: selection mode, bulk Share, share form.
  const gallery = new GalleryPage(page);
  const tile = page.getByRole("button", { name: new RegExp(filename, "i") });
  await expect(async () => {
    await gallery.scopeTo(workspace.repositoryName);
    await expect(tile).toBeVisible({ timeout: 5_000 });
  }).toPass({ timeout: INGEST_TIMEOUT });
  await page
    .getByRole("button", { name: t("assets.assetsPageHeader.selectionMode.label"), exact: true })
    .filter({ visible: true })
    .click();
  await tile.click();
  await page
    .getByRole("button", { name: new RegExp(`^${t("assets.assetsPageHeader.actions.title")}`) })
    .filter({ visible: true })
    .click();
  await page
    .getByRole("menuitem", {
      name: t("assets.assetsPageHeader.bulkActions.share.label"),
      exact: true,
    })
    .click();

  const shareDialog = page.getByRole("dialog", { name: t("share.create.title") });
  await expect(shareDialog).toBeVisible();
  await shareDialog.getByPlaceholder(t("share.create.fields.title.placeholder")).fill(title);
  // Allow download without Include originals: the recipient gets web versions.
  await shareDialog.getByRole("switch", { name: t("share.create.fields.allowDownload.label") }).click();
  await expect(shareDialog.getByRole("switch", { name: t("share.create.fields.includeOriginals.label") })).not.toBeChecked();
  const createdResponse = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === "/api/v1/share-links" &&
      response.request().method() === "POST",
  );
  await shareDialog.getByRole("button", { name: t("share.create.submit"), exact: true }).click();
  const createResponse = await createdResponse;
  expect(createResponse.status()).toBe(200);
  const created = (await createResponse.json()) as CreatedShare;
  if (!created.token || !created.share_id) throw new Error("share creation returned no token");
  expect(created.asset_count).toBe(1);
  expect(created.allow_download).toBe(true);
  expect(created.include_originals).toBe(false);

  // The link the owner copies is the recipient's only capability.
  const createdDialog = page.getByRole("dialog", { name: t("share.create.createdTitle") });
  const shareURL = await createdDialog.getByRole("textbox").inputValue();
  expect(new URL(shareURL).pathname).toBe(`/s/${created.token}`);
  await createdDialog.getByRole("button", { name: t("common.done"), exact: true }).click();

  // The recipient has a fresh browser: no cookies, no stored session.
  const recipient = await browser.newContext({ locale: "en-US" });
  try {
    expect(await recipient.cookies()).toEqual([]);
    const publicPage = await recipient.newPage();
    const authorizedRequests: string[] = [];
    publicPage.on("request", (request) => {
      if (request.headers()["authorization"]) authorizedRequests.push(request.url());
    });

    const metadataPath = `/api/v1/public/shares/${created.token}`;
    const thumbnailPath = `${metadataPath}/assets/${assetID}/thumbnail?size=medium`;
    const metadata = publicPage.waitForResponse(
      (response) => new URL(response.url()).pathname === metadataPath,
    );
    const assets = publicPage.waitForResponse(
      (response) => new URL(response.url()).pathname === `${metadataPath}/assets/list`,
    );
    await publicPage.goto(shareURL);
    const metadataResponse = await metadata;
    expect(metadataResponse.status()).toBe(200);
    expect(((await metadataResponse.json()) as PublicShare).title).toBe(title);
    const assetsResponse = await assets;
    expect(assetsResponse.status()).toBe(200);
    const listed = (await assetsResponse.json()) as PublicAssets;
    expect(listed.items?.map((item) => item.asset_id)).toEqual([assetID]);
    await expect(publicPage).toHaveURL(new RegExp(`/s/${created.token}$`));
    await expect(publicPage.getByRole("heading", { level: 1, name: title })).toBeVisible();
    // Thumbnail generation continues after ingest, so poll the recipient-side
    // endpoint rather than assume the media is ready.
    await expect.poll(() => publicStatus(thumbnailPath), { timeout: INGEST_TIMEOUT }).toBe(200);
    expect(authorizedRequests).toEqual([]);

    // The web version is the large WebP the Server made; the link hands out
    // no original, one by one or in the archive.
    const webVersionPath = `${metadataPath}/assets/${assetID}/web-version`;
    await expect.poll(() => publicStatus(webVersionPath), { timeout: INGEST_TIMEOUT }).toBe(200);
    expect(await publicStatus(`${metadataPath}/assets/${assetID}/original`)).toBe(403);
    const webName = filename.replace(/\.jpg$/, ".webp");

    // Download web versions: the archive holds the photo's WebP and not its original.
    const archived = publicPage.waitForEvent("download");
    await publicPage
      .getByRole("button", { name: t("share.public.header.downloadWebVersions"), exact: true })
      .click();
    const archive = await downloaded(await archived);
    expect(zipEntryNames(archive)).toEqual([webName]);

    // The viewer's Download saves that one photo's web version.
    await publicPage.getByRole("button", { name: t("share.public.grid.open", { position: 1 }), exact: true }).click();
    const single = publicPage.waitForEvent("download");
    await publicPage
      .getByRole("button", { name: t("share.public.lightbox.downloadWebVersion"), exact: true })
      .click();
    const one = await single;
    expect(one.suggestedFilename()).toBe(webName);
    expect(isWebP(await downloaded(one))).toBe(true);
    await publicPage.keyboard.press("Escape");
    expect(authorizedRequests).toEqual([]);

    // Revoke through the owner's Shared Links page.
    await page.goto("/collections/shared-links");
    const row = page.getByRole("row").filter({ hasText: title });
    // The page still has the link's address to give; the column cuts it on
    // screen, so it is found by its label.
    const address = row.getByLabel(`/s/${created.token}`, { exact: true });
    await expect(address).toBeVisible();
    await expect(row.getByRole("button", { name: t("share.manage.actions.copy"), exact: true })).toBeVisible();
    const revoked = page.waitForResponse(
      (response) =>
        new URL(response.url()).pathname === `/api/v1/share-links/${created.share_id}/revoke` &&
        response.request().method() === "POST",
    );
    await row.getByRole("button", { name: t("common.moreActions"), exact: true }).click();
    await page
      .getByRole("menuitem", { name: t("share.manage.actions.revoke"), exact: true })
      .click();
    await page
      .getByRole("alertdialog")
      .getByRole("button", { name: t("share.manage.revoke.confirm"), exact: true })
      .click();
    const revokeResponse = await revoked;
    expect(revokeResponse.status()).toBe(200);
    expect(((await revokeResponse.json()) as RevokedShare).status).toBe("revoked");

    // A revoked link says so, on every public endpoint, and keeps no address.
    await expect(address).toHaveCount(0);
    const refused = publicPage.waitForResponse(
      (response) => new URL(response.url()).pathname === metadataPath,
    );
    await publicPage.reload();
    expect((await refused).status()).toBe(410);
    await expect(publicPage.getByText(t("share.public.revoked.title"))).toBeVisible();
    await expect(publicPage.getByRole("heading", { level: 1, name: title })).toHaveCount(0);
    expect(await publicStatus(metadataPath)).toBe(410);
    expect(await publicStatus(thumbnailPath)).toBe(410);
    expect(authorizedRequests).toEqual([]);
  } finally {
    await recipient.close();
  }
});
