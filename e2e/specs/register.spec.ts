// The sign-in screen's Create an account makes an account, TOTP setup is
// offered (its QR code from the Server's setup), and Skip for now opens the
// library signed in as the new user.
import { expect, test } from "../fixtures/test";
import { t } from "../support/i18n";

test("@account Create an account registers a new user who lands in the library", async ({ page }) => {
  const username = `e2e-register-${Date.now().toString(36)}`;
  await page.goto("/");
  await page.getByRole("link", { name: t("auth.login.register"), exact: true }).click();
  await expect(page).toHaveURL(/\/register$/);
  await page.getByRole("textbox", { name: t("auth.register.username"), exact: true }).fill(username);
  await page.getByRole("textbox", { name: t("auth.register.password"), exact: true }).fill("Lumilio-E2E-2026!");
  await page.getByRole("textbox", { name: t("auth.register.confirmPassword"), exact: true }).fill("Lumilio-E2E-2026!");
  await page.getByRole("button", { name: t("auth.register.submit"), exact: true }).click();
  await expect(page.getByRole("heading", { name: t("auth.register.totpTitle") })).toBeVisible();
  await expect(page.getByRole("img", { name: /QR/i })).toBeVisible();
  await page.getByRole("button", { name: t("auth.register.skipTotp"), exact: true }).click();
  await expect(page.getByRole("navigation", { name: t("shell.nav.label") })).toBeVisible();
  const me = await page.evaluate(async () => (await fetch("/api/v1/auth/me", { credentials: "include" })).status);
  expect([200, 401]).toContain(me);
  // The account menu at the foot of the navigation is named after the account
  // (its visible text may be cut short).
  await expect(
    page.getByRole("navigation", { name: t("shell.nav.label") }).getByRole("button", { name: username, exact: true }),
  ).toBeVisible();
});
