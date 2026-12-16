// Phase 2 probe against the frozen Server: an admin with TOTP signs in
// through the MFA step, the sixth digit submits it, then the account menu in
// the navigation signs out back to /login. Mirrors the second half of the
// frozen auth-totp-bootstrap.spec.ts, whose first half (the bootstrap wizard)
// is not ported yet. Locators follow the plan's E2E parity rules.
import { expect, test } from "../fixtures/test";
import { t } from "../support/i18n";
import { totpCode } from "../support/totp";

async function api(path: string, init: { method?: string; body?: unknown; token?: string } = {}) {
  const response = await fetch(process.env.LUMILIO_E2E_BASE_URL + path, {
    method: init.method ?? "GET",
    headers: { "content-type": "application/json", ...(init.token ? { authorization: `Bearer ${init.token}` } : {}) },
    body: init.body === undefined ? undefined : JSON.stringify(init.body),
  });
  const body = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(`${path}: ${response.status} ${JSON.stringify(body)}`);
  return body;
}

test("an admin with TOTP signs in with the code and signs out from the account menu", async ({ page, workspace }) => {
  test.setTimeout(90_000);
  const { token } = await api("/api/v1/auth/login", { method: "POST", body: { username: workspace.username, password: workspace.password } });
  // A TOTP mutation needs a fresh password verification first.
  const { security_token } = await api("/api/v1/auth/security/verify", {
    method: "POST",
    token,
    body: { current_password: workspace.password, purpose: "totp_setup" },
  });
  const setup = await api("/api/v1/auth/mfa/totp/setup", { method: "POST", token, body: { security_token } });
  const enrollment = totpCode(setup.secret);
  await api("/api/v1/auth/mfa/totp/enable", { method: "POST", token, body: { setup_token: setup.setup_token, code: enrollment } });

  await page.goto("/login");
  await page.getByRole("textbox", { name: t("auth.login.username"), exact: true }).fill(workspace.username);
  await page.getByRole("button", { name: t("auth.login.continue") }).click();
  await page.getByRole("textbox", { name: t("auth.login.password"), exact: true }).fill(workspace.password);
  const loginResponse = page.waitForResponse((r) => r.request().method() === "POST" && new URL(r.url()).pathname === "/api/v1/auth/login");
  await page.getByRole("button", { name: t("auth.login.signIn") }).click();
  const login = await (await loginResponse).json();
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
