// Ported from web/e2e/specs/auth-session.spec.ts ("browser logout clears
// local credentials and revokes its refresh token") for frontend/. One change:
// the CSRF proof is fetched with the browser's refresh cookie instead of read
// from localStorage, where frontend/ keeps nothing (contract 8; parity log).
import type { APIRequestContext, APIResponse } from "playwright/test";
import { expect, test } from "../fixtures/test";
import { LoginPage } from "../pages/login.page";
import { t } from "../support/i18n";

async function refreshWithCredential(request: APIRequestContext, refreshToken: string, csrfToken: string): Promise<APIResponse> {
  return request.post("/api/v1/auth/refresh", {
    headers: { cookie: `lumilio_refresh=${refreshToken}`, "x-csrf-token": csrfToken },
  });
}

test("@auth-hardening browser logout clears local credentials and revokes its refresh token", async ({ page, request, workspace }) => {
  await new LoginPage(page).signIn(workspace.username, workspace.password);

  const accountButton = page
    .getByRole("navigation", { name: t("shell.nav.label") })
    .getByRole("button", { name: workspace.username, exact: true });
  await expect(accountButton).toHaveCount(1);
  await accountButton.click();

  const browserRefreshCookie = (await page.context().cookies()).find((cookie) => cookie.name === "lumilio_refresh");
  if (!browserRefreshCookie) throw new Error("authenticated browser has no refresh cookie");
  expect(browserRefreshCookie.httpOnly).toBe(true);
  const proof = await request.get("/api/v1/auth/csrf", { headers: { cookie: `lumilio_refresh=${browserRefreshCookie.value}` } });
  const browserCSRFToken = ((await proof.json()) as { csrfToken?: string }).csrfToken;
  if (!browserCSRFToken) throw new Error("authenticated browser session has no CSRF proof");
  expect(await page.evaluate(() => Object.keys(window.localStorage).some((key) => /refresh.*token/i.test(key)))).toBe(false);

  const logoutResponsePromise = page.waitForResponse(
    (incoming) => incoming.request().method() === "POST" && new URL(incoming.url()).pathname === "/api/v1/auth/logout",
  );
  await page.getByRole("menuitem", { name: t("shell.account.signOut"), exact: true }).click();

  const logoutResponse = await logoutResponsePromise;
  expect(logoutResponse.ok()).toBe(true);
  await expect(page).toHaveURL(/\/login$/);

  expect((await refreshWithCredential(request, browserRefreshCookie.value, browserCSRFToken)).status()).toBe(401);
  expect((await page.context().cookies()).some((cookie) => cookie.name === "lumilio_refresh")).toBe(false);
  await expect.poll(() => page.evaluate(() => Object.keys(window.localStorage).filter((key) => /token/i.test(key)))).toEqual([]);
});
