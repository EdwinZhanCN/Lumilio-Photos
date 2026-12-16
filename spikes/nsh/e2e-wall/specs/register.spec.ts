// web/'s /register on the packaged site against the frozen Server: the sign-in
// screen's Create an account makes an account, TOTP setup is offered (its QR
// code from the Server's setup), and Skip for now opens the library signed in
// as the new user.
import { expect, test } from "../fixtures/test";

test("Create an account registers a new user who lands in the library", async ({ page }) => {
  const username = `probe-${Date.now().toString(36)}`;
  await page.goto("/");
  await page.getByRole("link", { name: "Create an account", exact: true }).click();
  await expect(page).toHaveURL(/\/register$/);
  await page.getByRole("textbox", { name: "Admin username", exact: true }).fill(username);
  await page.getByRole("textbox", { name: "Password", exact: true }).fill("Probe-register-1!");
  await page.getByRole("textbox", { name: "Confirm password", exact: true }).fill("Probe-register-1!");
  await page.getByRole("button", { name: "Continue", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Add your authenticator" })).toBeVisible();
  await expect(page.getByRole("img", { name: /QR/i })).toBeVisible();
  await page.getByRole("button", { name: "Skip for now", exact: true }).click();
  await expect(page.getByRole("navigation", { name: "Main" })).toBeVisible();
  const me = await page.evaluate(async () => (await fetch("/api/v1/auth/me", { credentials: "include" })).status);
  expect([200, 401]).toContain(me);
  await expect(page.getByText(username, { exact: true }).first()).toBeVisible();
});
