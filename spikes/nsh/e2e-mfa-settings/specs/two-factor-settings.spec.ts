// A probe-stack check, not a frozen spec: against the frozen Server, the
// signed-in admin turns two-factor on from Settings → Account (password, the
// setup key, a code, the recovery codes), regenerates the recovery codes with
// one of them, adds and removes a passkey (a CDP virtual authenticator, as
// e2e-passkey) with others, and turns it off again with an authenticator
// code. The Server reports each state.
import { expect, test } from "playwright/test";
import { LoginPage } from "../../e2e-ported/pages/login.page";
import { nextTOTPCode, totpCode } from "../../e2e-mfa/support/totp";

test("two-factor turns on, adds and removes a passkey, regenerates its codes and turns off", async ({ page }) => {
  test.setTimeout(150_000);
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("WebAuthn.enable");
  await cdp.send("WebAuthn.addVirtualAuthenticator", {
    options: { protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true },
  });
  const registered: string[] = [];
  cdp.on("WebAuthn.credentialAdded", () => registered.push("added"));
  const password = process.env.PROBE_PASSWORD!;
  await new LoginPage(page).signIn(process.env.PROBE_USERNAME!, password);
  await page.goto("/settings/account");
  // Manage: the authenticator's, then the passkeys'.
  await page.getByRole("button", { name: "Manage", exact: true }).first().click();
  const authenticator = page.getByRole("dialog", { name: "Authenticator App" });
  await expect(authenticator).toContainText("Not configured yet. Secure your account with TOTP.");
  await authenticator.getByRole("button", { name: "Enable TOTP" }).click();
  await expect(page).toHaveURL(/\/mfa\?mfa=setup$/);

  await expect(page.getByRole("heading", { name: "Confirm account security" })).toBeVisible();
  await page.getByRole("textbox", { name: "Current password" }).fill(password);
  await page.getByRole("button", { name: "Continue", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Add your authenticator" })).toBeVisible();
  await expect(page.getByRole("img", { name: "Authenticator QR code" })).toBeVisible();
  await page.getByRole("button", { name: "Can’t scan? Enter key manually" }).click();
  const secret = (await page.getByText(/^[A-Z2-7]{16,}$/).first().textContent())!.trim();
  const first = totpCode(secret);
  await page.getByRole("textbox", { name: "Enter the 6-digit code" }).fill(first);
  await page.getByRole("button", { name: "Verify & enable" }).click();
  await expect(page.getByRole("heading", { name: "Recovery codes" })).toBeVisible();
  const codes = (await page.getByTestId("recovery-codes").innerText()).split(/\s+/).filter(Boolean);
  expect(codes.length).toBeGreaterThan(0);
  await page.getByRole("checkbox", { name: "I’ve saved my recovery codes somewhere safe" }).check();
  await page.getByRole("button", { name: "Done", exact: true }).click();
  await expect(page).toHaveURL(/\/settings\/account$/);
  await expect(page.getByText("Enabled", { exact: true })).toBeVisible();

  // A passkey on top of TOTP, added and removed, each confirmed with a recovery code.
  await page.getByRole("button", { name: "Manage", exact: true }).nth(1).click();
  const passkeys = page.getByRole("dialog", { name: "Passkeys" });
  await expect(passkeys).toContainText("No passkeys enrolled yet");
  const confirm = async (recovery: string) => {
    await passkeys.getByRole("textbox", { name: "Password" }).fill(password);
    await passkeys.getByRole("radiogroup", { name: "Verification method" }).getByRole("radio", { name: "Recovery code" }).click();
    await passkeys.getByRole("textbox", { name: "Recovery code" }).fill(recovery);
  };
  await confirm(codes[1]!);
  await passkeys.getByRole("button", { name: "Add Passkey" }).click();
  await expect(passkeys.getByText("Passkey added successfully.")).toBeVisible();
  expect(registered).toEqual(["added"]);
  await expect(passkeys.getByRole("list", { name: "Passkeys" }).getByRole("listitem")).toHaveCount(1);
  await confirm(codes[2]!);
  await passkeys.getByRole("list", { name: "Passkeys" }).getByRole("button", { name: "Remove" }).click();
  await expect(passkeys.getByText("Passkey removed successfully.")).toBeVisible();
  await expect(passkeys).toContainText("No passkeys enrolled yet");
  await passkeys.getByRole("button", { name: "Close", exact: true }).click();
  await expect(passkeys).toBeHidden();

  // New recovery codes, confirmed with one of the old ones.
  await page.goto("/mfa");
  await expect(page.getByRole("heading", { name: "Two-factor is on" })).toBeVisible();
  await page.getByRole("button", { name: "Regenerate recovery codes" }).click();
  await page.getByRole("textbox", { name: "Current password" }).fill(password);
  await page.getByRole("radiogroup", { name: "Existing factor" }).getByRole("radio", { name: "Recovery code" }).click();
  await page.getByRole("textbox", { name: "Current authenticator or recovery code" }).fill(codes[0]!);
  await page.getByRole("button", { name: "Generate new recovery codes" }).click();
  await expect(page.getByRole("heading", { name: "Recovery codes" })).toBeVisible();
  const fresh = (await page.getByTestId("recovery-codes").innerText()).split(/\s+/).filter(Boolean);
  expect(fresh).not.toContain(codes[0]);
  await page.getByRole("checkbox", { name: "I’ve saved my recovery codes somewhere safe" }).check();
  await page.getByRole("button", { name: "Done", exact: true }).click();

  // Off again, with a fresh authenticator code (the Server refuses a reused one).
  await page.goto("/mfa?action=disable");
  await expect(page.getByRole("heading", { name: "Disable TOTP" })).toBeVisible();
  await page.getByRole("textbox", { name: "Current password" }).fill(password);
  await page.getByRole("textbox", { name: "Current authenticator or recovery code" }).fill(await nextTOTPCode(secret, first));
  await page.getByRole("button", { name: "Disable TOTP" }).click();
  await expect(page.getByRole("heading", { name: "Two-factor authentication" })).toBeVisible();
  await page.goto("/settings/account");
  await expect(page.getByText("Disabled", { exact: true })).toBeVisible();
});
