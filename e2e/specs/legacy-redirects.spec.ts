// A retired route a bookmark may hold lands on the current page with its
// query, and /upload opens the Upload dialog on the wall.
import { expect, test } from "../fixtures/test";
import { LoginPage } from "../pages/login.page";
import { t } from "../support/i18n";

test("@library retired routes redirect to the current pages", async ({ page, workspace }) => {
  await page.goto("/");
  await new LoginPage(page).signIn(workspace.username, workspace.password);
  await expect(page.getByRole("navigation", { name: t("shell.nav.label") })).toBeVisible();

  await page.goto("/collections?from=bookmark");
  await expect(page).toHaveURL(/\/collections\/albums\?from=bookmark$/);
  await page.goto("/lumilio");
  await expect(page).toHaveURL(/\/collections\/pinboard$/);
  await page.goto("/server-monitor?tab=jobs");
  await expect(page).toHaveURL(/\/settings\/processing$/);
  await page.goto("/upload");
  await expect(page).toHaveURL(/\/$|\/assets$/);
  await expect(page.getByRole("dialog", { name: t("upload.dialog.title") })).toBeVisible();
});
