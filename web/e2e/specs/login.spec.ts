import { expect, test } from "../fixtures/test";
import { LoginPage } from "../pages/login.page";
import { t } from "../support/i18n";

test("@smoke administrator signs in and reaches the library", async ({ page, workspace }) => {
  await new LoginPage(page).signIn(workspace.username, workspace.password);
  await expect(page.getByRole("navigation", { name: t("shell.nav.label") })).toBeVisible();
});
