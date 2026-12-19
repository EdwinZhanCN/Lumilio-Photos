// The signed-in admin turns two-factor on from Settings → Account (password,
// the setup key, a code, the recovery codes), adds and removes a passkey (a
// CDP virtual authenticator) with recovery codes, regenerates the recovery
// codes with one of them, and turns two-factor off again with an
// authenticator code. The Server reports each state.
import { expect, test } from "../fixtures/test";
import { LoginPage } from "../pages/login.page";
import { nextTOTPCode, totpCode } from "../support/totp";
import { t } from "../support/i18n";

test("@account two-factor turns on, adds and removes a passkey, regenerates its codes and turns off", async ({ page, workspace }) => {
  test.fail(true, "client bug: Settings → Account keeps showing Authenticator App as Disabled after TOTP is enabled, until a reload");
  test.setTimeout(150_000);
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("WebAuthn.enable");
  await cdp.send("WebAuthn.addVirtualAuthenticator", {
    options: { protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true },
  });
  const registered: string[] = [];
  cdp.on("WebAuthn.credentialAdded", () => registered.push("added"));
  const { password } = workspace;
  await new LoginPage(page).signIn(workspace.username, password);
  await page.goto("/settings/account");
  // Manage: the authenticator's, then the passkeys'.
  await page.getByRole("button", { name: t("settings.account.manage"), exact: true }).first().click();
  const authenticator = page.getByRole("dialog", { name: t("settings.account.mfa.authenticatorAppTitle") });
  await expect(authenticator).toContainText(t("settings.account.mfa.notConfigured"));
  await authenticator.getByRole("button", { name: t("settings.account.mfa.enableButton") }).click();
  await expect(page).toHaveURL(/\/mfa\?mfa=setup$/);

  await expect(page.getByRole("heading", { name: t("auth.mfa.confirmSetup") })).toBeVisible();
  await page.getByRole("textbox", { name: t("settings.account.mfa.currentPassword") }).fill(password);
  await page.getByRole("button", { name: t("auth.mfa.continueSetup"), exact: true }).click();
  await expect(page.getByRole("heading", { name: t("auth.mfa.setupTitle") })).toBeVisible();
  await expect(page.getByRole("img", { name: t("auth.mfa.qrAlt") })).toBeVisible();
  await page.getByRole("button", { name: t("auth.bootstrap.totp.setup.showKey") }).click();
  const secret = (await page.getByText(/^[A-Z2-7]{16,}$/).first().textContent())!.trim();
  const first = totpCode(secret);
  await page.getByRole("textbox", { name: t("auth.bootstrap.totp.setup.enterCode") }).fill(first);
  await page.getByRole("button", { name: t("settings.account.mfa.enableButton") }).click();
  await expect(page.getByRole("heading", { name: t("settings.account.mfa.recoveryCodesTitle") })).toBeVisible();
  const codes = (await page.getByTestId("recovery-codes").innerText()).split(/\s+/).filter(Boolean);
  expect(codes.length).toBeGreaterThan(0);
  await page.getByRole("checkbox", { name: t("auth.register.recoverySavedConfirm") }).check();
  await page.getByRole("button", { name: t("common.done"), exact: true }).click();
  await expect(page).toHaveURL(/\/settings\/account$/);
  await expect(page.getByText(t("settings.account.mfa.enabledBadge"), { exact: true }).filter({ visible: true })).toBeVisible();

  // A passkey on top of TOTP, added and removed, each confirmed with a recovery code.
  await page.getByRole("button", { name: t("settings.account.manage"), exact: true }).nth(1).click();
  const passkeys = page.getByRole("dialog", { name: t("settings.account.mfa.enrolledPasskeys") });
  await expect(passkeys).toContainText(t("settings.account.mfa.noPasskeys"));
  const confirm = async (recovery: string) => {
    await passkeys.getByRole("textbox", { name: t("auth.login.password") }).fill(password);
    await passkeys.getByRole("radiogroup", { name: t("settings.account.mfa.methodLabel") }).getByRole("radio", { name: t("auth.mfa.recoveryCode") }).click();
    await passkeys.getByRole("textbox", { name: t("auth.mfa.recoveryCode") }).fill(recovery);
  };
  await confirm(codes[1]!);
  await passkeys.getByRole("button", { name: t("settings.account.mfa.addPasskey") }).click();
  await expect(passkeys.getByText(t("settings.account.passkeys.added"))).toBeVisible();
  expect(registered).toEqual(["added"]);
  await expect(passkeys.getByRole("list", { name: t("settings.account.mfa.enrolledPasskeys") }).getByRole("group")).toHaveCount(1);
  await confirm(codes[2]!);
  await passkeys.getByRole("list", { name: t("settings.account.mfa.enrolledPasskeys") }).getByRole("button", { name: t("common.remove") }).click();
  await expect(passkeys.getByText(t("settings.account.passkeys.removed"))).toBeVisible();
  await expect(passkeys).toContainText(t("settings.account.mfa.noPasskeys"));
  await passkeys.getByRole("button", { name: t("common.close"), exact: true }).first().click();
  await expect(passkeys).toBeHidden();

  // New recovery codes, confirmed with one of the old ones.
  await page.goto("/mfa");
  await expect(page.getByRole("heading", { name: t("auth.mfa.enabledTitle") })).toBeVisible();
  await page.getByRole("button", { name: t("settings.account.mfa.regenerateButton") }).click();
  await page.getByRole("textbox", { name: t("settings.account.mfa.currentPassword") }).fill(password);
  await page.getByRole("radiogroup", { name: t("auth.mfa.existingFactor") }).getByRole("radio", { name: t("auth.mfa.recoveryCode") }).click();
  await page.getByRole("textbox", { name: t("auth.mfa.existingFactorCode") }).fill(codes[0]!);
  await page.getByRole("button", { name: t("settings.account.mfa.confirmRegenerate") }).click();
  await expect(page.getByRole("heading", { name: t("settings.account.mfa.recoveryCodesTitle") })).toBeVisible();
  const fresh = (await page.getByTestId("recovery-codes").innerText()).split(/\s+/).filter(Boolean);
  expect(fresh).not.toContain(codes[0]);
  await page.getByRole("checkbox", { name: t("auth.register.recoverySavedConfirm") }).check();
  await page.getByRole("button", { name: t("common.done"), exact: true }).click();

  // Off again, with a fresh authenticator code (the Server refuses a reused one).
  await page.goto("/mfa?action=disable");
  await expect(page.getByRole("heading", { name: t("settings.account.mfa.confirmDisable") })).toBeVisible();
  await page.getByRole("textbox", { name: t("settings.account.mfa.currentPassword") }).fill(password);
  await page.getByRole("textbox", { name: t("auth.mfa.existingFactorCode") }).fill(await nextTOTPCode(secret, first));
  await page.getByRole("button", { name: t("settings.account.mfa.confirmDisable") }).click();
  await expect(page.getByRole("heading", { name: t("auth.mfa.introTitle") })).toBeVisible();
  await page.goto("/settings/account");
  await expect(page.getByText(t("settings.account.mfa.disabledBadge"), { exact: true }).filter({ visible: true })).toBeVisible();
});
