import type { Page } from "playwright/test";
import { expect } from "playwright/test";
import { t } from "./i18n.ts";

/** Enters selection mode on an assets page and selects one asset by filename. */
export async function selectAsset(page: Page, filename: string) {
  await page
    .getByRole("button", { name: t("assets.assetsPageHeader.selectionMode.label"), exact: true })
    .filter({ visible: true })
    .click();
  await page.getByRole("button", { name: new RegExp(filename, "i") }).click();
}

interface BulkActionOptions {
  /**
   * The library's many actions live in the Actions menu; the Trash and Missing
   * views have two or three, which are buttons in the selection bar.
   */
  menu?: boolean;
  /** The i18n key of the confirm button, when the action is irreversible. */
  confirmKey?: string;
}

/**
 * Runs one bulk action from the selection bar and returns the successful
 * response of the endpoint it must call. A reversible action (Move to Trash,
 * Restore) runs at once; an irreversible one asks in a dialog first.
 */
export async function runBulkAction(
  page: Page,
  actionKey: string,
  endpoint: string,
  { menu = false, confirmKey }: BulkActionOptions = {},
) {
  // The bundle is read without plural rules: pass the singular key (`..._one`) of a counted label.
  const name = t(actionKey, { count: 1 });
  if (menu) {
    await page
      .getByRole("button", { name: new RegExp(`^${t("assets.assetsPageHeader.actions.title")}`) })
      .filter({ visible: true })
      .click();
  }
  const response = page.waitForResponse(
    (candidate) =>
      candidate.request().method() === "POST" && new URL(candidate.url()).pathname === endpoint,
  );
  await (
    menu
      ? page.getByRole("menuitem", { name, exact: true })
      : page.getByRole("button", { name, exact: true }).filter({ visible: true })
  ).click();
  if (confirmKey) {
    // The bar button and the dialog's confirm button can share a name; scope to the dialog.
    await page
      .getByRole("alertdialog")
      .or(page.getByRole("dialog"))
      .getByRole("button", { name: t(confirmKey), exact: true })
      .filter({ visible: true })
      .click();
  }
  const completed = await response;
  expect(completed.ok()).toBe(true);
  return completed;
}
