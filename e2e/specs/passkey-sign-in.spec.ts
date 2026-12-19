// The passkey round trip: first-run setup enrols the admin's passkey through
// the host's webauthn.create, then the login form's passkey step signs in
// through webauthn.get. Chromium's virtual authenticator stands in for the
// platform one. First-run needs an uninitialized instance, so the spec starts
// from a fresh install and runs after every other slice.
import { expect, test } from "../fixtures/test";
import { freshInstall } from "../support/container";
import { t } from "../support/i18n";
import { totpCode } from "../support/totp";

const username = "e2e-passkey";
const password = "Lumilio-E2E-2026!";

test.describe.configure({ retries: 0 });

test("@passkey first-run setup enrols a passkey, and the login form signs in with it", async ({ page }) => {
  test.setTimeout(270_000);
  await freshInstall();
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("WebAuthn.enable");
  await cdp.send("WebAuthn.addVirtualAuthenticator", {
    options: { protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true },
  });
  const events: string[] = [];
  cdp.on("WebAuthn.credentialAdded", () => events.push("registered"));
  cdp.on("WebAuthn.credentialAsserted", () => events.push("asserted"));

  await page.goto("/bootstrap");
  await page.getByRole("textbox", { name: t("auth.register.username"), exact: true }).fill(username);
  await page.getByRole("textbox", { name: t("auth.register.password"), exact: true }).fill(password);
  await page.getByRole("textbox", { name: t("auth.register.confirmPassword"), exact: true }).fill(password);
  const setupResponse = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/v1/auth/mfa/totp/setup");
  await page.getByRole("button", { name: t("auth.bootstrap.admin.submit") }).click();
  const secret = ((await (await setupResponse).json()) as { secret: string }).secret;
  await page.getByRole("button", { name: t("auth.bootstrap.repository.submit") }).click();

  const enrolCode = totpCode(secret);
  await page.locator('input[inputmode="numeric"]').fill(enrolCode);
  await page.getByRole("button", { name: t("auth.register.verifyAndEnable") }).click();

  // The passkey step asks for a fresh code (security verify), then creates it.
  const action = page.getByRole("button", { name: t("auth.bootstrap.passkey.action") });
  await expect(action).toBeVisible();
  let code = totpCode(secret);
  if (code === enrolCode) {
    await page.waitForTimeout((30 - (Math.floor(Date.now() / 1000) % 30)) * 1000 + 150);
    code = totpCode(secret);
  }
  await page.locator('input[inputmode="numeric"]').fill(code);
  const verified = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/v1/auth/mfa/passkeys/verify");
  await action.click();
  expect((await verified).ok()).toBe(true);
  expect(events).toEqual(["registered"]);

  await page.getByRole("checkbox", { name: t("auth.bootstrap.recovery.savedConfirm"), exact: true }).check();
  await page.getByRole("button", { name: t("auth.bootstrap.recovery.cta") }).click();
  await page.getByRole("button", { name: t("auth.bootstrap.photos.open") }).click();
  const nav = page.getByRole("navigation", { name: t("shell.nav.label") });
  await nav.getByRole("button", { name: username, exact: true }).click();
  await page.getByRole("menuitem", { name: t("shell.account.signOut"), exact: true }).click();
  await expect(page).toHaveURL(/\/login$/);

  await page.getByRole("textbox", { name: t("auth.login.username"), exact: true }).fill(username);
  await page.getByRole("button", { name: t("auth.login.continue") }).click();
  const signIn = page.getByRole("button", { name: t("auth.login.passkeySubmit") });
  await expect(signIn).toBeVisible();
  const loggedIn = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/v1/auth/passkeys/login/verify");
  await signIn.click();
  expect((await loggedIn).ok()).toBe(true);
  await expect(nav).toBeVisible();
  expect(events).toEqual(["registered", "asserted"]);
});
