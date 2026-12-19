// The sidebar's status line says what the Server and processing report and
// opens Processing; Settings → Server keeps the health check interval across a
// reload (a local preference), saves a geocoding change to the Server, and
// lists the runtime configuration the Server reports.
import { expect, test } from "../fixtures/test";
import { LoginPage } from "../pages/login.page";
import { t } from "../support/i18n";

test("@settings the status line opens Processing, and Server settings save and show the Server's facts", async ({ page, request, workspace }) => {
  const { username, password, token } = workspace;
  const auth = { authorization: `Bearer ${token}` };
  const settings = async () => ((await (await request.get("/api/v1/settings/system", { headers: auth })).json()) as { geocoding: { language: string } });
  const runtime = (await (await request.get("/api/v1/settings/runtime-info", { headers: auth })).json()) as { environment: string; log_level: string };

  await new LoginPage(page).signIn(username, password);
  const nav = page.getByRole("navigation", { name: t("shell.nav.label"), exact: true });
  const line = nav.getByRole("link", { name: /^(Up to date|Processing( \d+)? assets?|\d+ assets? needs? attention)$/ });
  await expect(line).toBeVisible({ timeout: 20_000 });
  await line.click();
  await expect(page).toHaveURL(/\/settings\/processing$/);

  await page.goto("/settings/server");
  const slider = page.getByRole("slider", { name: t("settings.serverSettings.healthCheckInterval") });
  await expect(page.getByText("30.0 s", { exact: true })).toBeVisible();
  await slider.focus();
  await page.keyboard.press("ArrowRight");
  await expect(page.getByText("30.5 s", { exact: true })).toBeVisible();
  await page.reload();
  await expect(page.getByText("30.5 s", { exact: true })).toBeVisible();
  // Each section has its own Reset: the interval's is in its group.
  await page.getByRole("group", { name: t("settings.serverSettings.healthCheckInterval") }).getByRole("button", { name: t("settings.section.reset"), exact: true }).click();
  await expect(page.getByText("30.0 s", { exact: true })).toBeVisible();

  const before = (await settings()).geocoding.language;
  try {
    const language = page.getByRole("textbox", { name: t("settings.serverSettings.geocoding.languageLabel"), exact: true });
    await language.fill("fr");
    await page.getByRole("group", { name: t("settings.serverSettings.geocoding.title") }).getByRole("button", { name: t("settings.section.save"), exact: true }).click();
    await expect.poll(async () => (await settings()).geocoding.language).toBe("fr");
  } finally {
    await request.patch("/api/v1/settings/system", { headers: auth, data: { geocoding: { language: before } } });
  }

  // Each fact is a row of its label's text beside its value: the row holding
  // the label's text node.
  const facts = page.getByRole("group", { name: t("settings.serverSettings.runtimeInfoTitle") });
  const fact = (key: string) =>
    facts.getByText(t(key), { exact: true }).filter({ visible: true }).locator("xpath=../..");
  await expect(fact("settings.serverSettings.runtimeFields.environment")).toContainText(runtime.environment);
  await expect(fact("settings.serverSettings.runtimeFields.log_level")).toContainText(runtime.log_level);
});
