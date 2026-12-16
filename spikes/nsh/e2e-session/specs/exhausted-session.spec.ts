// Ported from web/e2e/specs/auth-session.spec.ts ("exhausted session clears
// user A before user B data loads") for frontend/. The flow and its isolation
// checks are the frozen test's. Changes, all from contract 8 (the access token
// lives in memory; parity log, Phase 2/3):
// - the probe has no Compose workspace: user A's token comes from a login,
//   the Repository is the Primary Repository, and the private JPEG is a
//   screenshot with a unique marker;
// - user A's CSRF proof comes from auth/csrf with the browser's refresh
//   cookie, not from localStorage;
// - expiring the session is the revoke plus a reload (frontend/ keeps no
//   access token to overwrite), and web/'s own legacy assets-state keys are
//   not seeded: frontend/ never had them;
// - user B's token is not read from localStorage; B's identity is checked by
//   the Server (B cannot see A's file) as in the frozen test.
import type { APIRequestContext } from "playwright/test";
import { expect, test } from "../fixtures/test";
import { chooseBrowseScope } from "../pages/gallery.page";
import { LoginPage } from "../pages/login.page";
import { t } from "../support/i18n";

async function userCanSeeAsset(request: APIRequestContext, token: string, filename: string): Promise<boolean> {
  const response = await request.post("/api/v1/assets/list", {
    headers: { authorization: `Bearer ${token}` },
    data: { query: filename, search_type: "filename", filter: {}, pagination: { limit: 50, offset: 0 }, stack_mode: "expanded" },
  });
  expect(response.ok(), await response.text()).toBe(true);
  const result = (await response.json()) as { items?: { media_item?: { primary_asset?: { original_filename?: string } } }[] };
  return result.items?.some((item) => item.media_item?.primary_asset?.original_filename === filename) ?? false;
}

test("@auth-hardening exhausted session clears user A before user B data loads", async ({ page, browser, request, workspace }, testInfo) => {
  test.setTimeout(150_000);
  const login = await request.post("/api/v1/auth/login", { data: { username: workspace.username, password: workspace.password } });
  expect(login.ok(), await login.text()).toBe(true);
  const token = ((await login.json()) as { token: string }).token;

  const privateFilename = `auth-isolation-${testInfo.parallelIndex}-${Date.now()}.jpg`;
  const painter = await browser.newPage();
  await painter.setContent(`<body style="margin:0;background:#884400"><p>${privateFilename}</p></body>`);
  const buffer = await painter.screenshot({ type: "jpeg" });
  await painter.close();
  const upload = await request.post("/api/v1/assets", {
    headers: { authorization: `Bearer ${token}` },
    multipart: { file: { name: privateFilename, mimeType: "image/jpeg", buffer } },
  });
  expect(upload.ok(), await upload.text()).toBe(true);
  const receiptId = ((await upload.json()) as { receipt_id: string }).receipt_id;
  await expect
    .poll(
      async () => {
        const status = await request.get(`/api/v1/assets/batch/operations?receipt_ids=${receiptId}`, { headers: { authorization: `Bearer ${token}` } });
        const operation = ((await status.json()) as { operations?: { terminal: boolean; success: boolean }[] }).operations?.[0];
        return operation?.terminal ? operation.success : false;
      },
      { timeout: 120_000, intervals: [500, 1_000, 2_000] },
    )
    .toBe(true);
  expect(await userCanSeeAsset(request, token, privateFilename)).toBe(true);

  await new LoginPage(page).signIn(workspace.username, workspace.password);
  await page.goto("/assets");
  await chooseBrowseScope(page, t("productTerms.primaryRepository"));
  await expect(page.getByLabel(new RegExp(privateFilename, "i"))).toBeVisible({ timeout: 30_000 });

  const userARefreshCookie = (await page.context().cookies()).find((cookie) => cookie.name === "lumilio_refresh");
  if (!userARefreshCookie) throw new Error("user A browser session was not stored");
  const proof = await request.get("/api/v1/auth/csrf", { headers: { cookie: `lumilio_refresh=${userARefreshCookie.value}` } });
  const csrfToken = ((await proof.json()) as { csrfToken?: string }).csrfToken;
  if (!csrfToken) throw new Error("user A browser session has no CSRF proof");

  const revoke = await request.post("/api/v1/auth/logout", {
    headers: { cookie: `lumilio_refresh=${userARefreshCookie.value}`, "x-csrf-token": csrfToken },
  });
  expect(revoke.ok(), await revoke.text()).toBe(true);
  await page.reload();

  await expect(page).toHaveURL(/\/login$/, { timeout: 30_000 });
  await expect
    .poll(() => page.evaluate(() => Object.keys(window.localStorage).filter((key) => /token/i.test(key))))
    .toEqual([]);

  const userB = `isolate${testInfo.parallelIndex}x${Date.now()}`;
  const registered = await request.post("/api/v1/auth/register/start", { data: { username: userB, password: workspace.password } });
  expect(registered.ok(), await registered.text()).toBe(true);
  const userBToken = ((await registered.json()) as { token: string }).token;
  expect(userBToken).not.toBe(token);

  let releaseListRequest: (() => void) | undefined;
  const listRequestGate = new Promise<void>((resolve) => {
    releaseListRequest = resolve;
  });
  let markListRequestStarted: (() => void) | undefined;
  const listRequestStarted = new Promise<void>((resolve) => {
    markListRequestStarted = resolve;
  });
  await page.route("**/api/v1/assets/list", async (route) => {
    markListRequestStarted?.();
    await listRequestGate;
    await route.continue();
  });

  try {
    const listResponse = page.waitForResponse(
      (response) => response.request().method() === "POST" && new URL(response.url()).pathname === "/api/v1/assets/list",
    );
    await new LoginPage(page).signIn(userB, workspace.password, /\/assets$/);
    await listRequestStarted;

    // While B's real response is held back, A's cached gallery must not render.
    await expect(page.getByLabel(new RegExp(privateFilename, "i"))).toHaveCount(0);

    releaseListRequest?.();
    const response = await listResponse;
    expect(response.ok(), await response.text()).toBe(true);
    await expect(page.getByLabel(new RegExp(privateFilename, "i"))).toHaveCount(0);
    expect(await userCanSeeAsset(request, userBToken, privateFilename)).toBe(false);
  } finally {
    releaseListRequest?.();
    await page.unroute("**/api/v1/assets/list");
  }
});
