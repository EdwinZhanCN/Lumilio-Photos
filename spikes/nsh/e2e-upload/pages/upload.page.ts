import type { Page } from "playwright/test";
import { t } from "../support/i18n";

export interface UploadFile {
  name: string;
  mimeType: string;
  buffer: Buffer;
}

/**
 * Uploads files through the shell's Upload dialog, the deliberate path: choose
 * the Repository, choose the files, press Upload. Resolves once the Server
 * accepted the bytes. Ingestion continues after that response, so a caller
 * that needs the Asset still waits for it to appear.
 */
export async function uploadThroughDialog(
  page: Page,
  repositoryName: string,
  files: UploadFile | UploadFile[],
) {
  await page.getByRole("button", { name: t("shell.upload"), exact: true }).click();
  const dialog = page.getByRole("dialog", { name: t("upload.dialog.title") });
  await dialog.getByRole("combobox", { name: t("upload.dialog.repository") }).click();
  await page.getByRole("option", { name: repositoryName }).click();

  const chooser = page.waitForEvent("filechooser");
  await dialog.getByRole("button", { name: t("upload.dialog.chooseFiles") }).click();
  await (await chooser).setFiles(files);

  // Navigating away mid-upload aborts it, so wait on the real accept response
  // rather than on a toast.
  const accepted = page.waitForResponse(
    (response) =>
      /\/api\/v1\/assets(\/batch)?$/.test(new URL(response.url()).pathname) &&
      response.request().method() === "POST" &&
      response.ok(),
    { timeout: 60_000 },
  );
  await dialog.getByRole("button", { name: t("upload.dialog.action"), exact: true }).click();
  await accepted;
}
