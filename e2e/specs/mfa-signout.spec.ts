// An admin with TOTP signs in through the MFA step, the sixth digit submits
// it, then the account menu in the navigation signs out back to /login.
import { expect, test } from "../fixtures/test";
import { api } from "../support/api";
import { t } from "../support/i18n";
import { totpCode } from "../support/totp";

test("@account an admin with TOTP signs in with the code and signs out from the account menu", async ({ page, workspace }) => {
  test.setTimeout(90_000);
  const { token } = workspace;
  // A TOTP mutation needs a fresh password verification first.
  const { security_token } = await api<{ security_token: string }>("/api/v1/auth/security/verify", {
    method: "POST",
    token,
    body: JSON.stringify({ current_password: workspace.password, purpose: "totp_setup" }),
  });
  const setup = await api<{ secret: string; setup_token: string }>("/api/v1/auth/mfa/totp/setup", {
    method: "POST",
    token,
    body: JSON.stringify({ security_token }),
  });
  const enrollment = totpCode(setup.secret);
  await api("/api/v1/auth/mfa/totp/enable", {
    method: "POST",
    token,
    body: JSON.stringify({ setup_token: setup.setup_token, code: enrollment }),
  });

  await page.goto("/login");
  await page.getByRole("textbox", { name: t("auth.login.username"), exact: true }).fill(workspace.username);
  await page.getByRole("button", { name: t("auth.login.continue") }).click();
  await page.getByRole("textbox", { name: t("auth.login.password"), exact: true }).fill(workspace.password);
  const loginResponse = page.waitForResponse((r) => r.request().method() === "POST" && new URL(r.url()).pathname === "/api/v1/auth/login");
  await page.getByRole("button", { name: t("auth.login.signIn") }).click();
  const login = (await (await loginResponse).json()) as { requires_mfa?: boolean; token?: string };
  expect(login.requires_mfa).toBe(true);
  expect(login.token).toBeUndefined();
  await expect(page.getByRole("heading", { name: t("auth.login.verifyTitle") })).toBeVisible();

  // A code different from the enrollment one (the Server rejects a replay).
  let code = totpCode(setup.secret);
  if (code === enrollment) {
    await page.waitForTimeout((30 - (Math.floor(Date.now() / 1000) % 30)) * 1000 + 150);
    code = totpCode(setup.secret);
  }
  await page.locator('input[inputmode="numeric"]').fill(code);
  await expect(page).toHaveURL(/\/$/);
  await expect(page.getByRole("navigation", { name: t("shell.nav.label") })).toBeVisible();

  await page.getByRole("navigation", { name: t("shell.nav.label") }).getByRole("button", { name: workspace.username, exact: true }).click();
  await page.getByRole("menuitem", { name: t("shell.account.signOut"), exact: true }).click();
  await expect(page).toHaveURL(/\/login$/);
  await expect(page.getByRole("textbox", { name: t("auth.login.username"), exact: true })).toBeVisible();
});
