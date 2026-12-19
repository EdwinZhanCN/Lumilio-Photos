// A probe-stack check, not a frozen spec: against the frozen Server, the
// sidebar's status line says what the Server and processing report and opens
// Processing; Settings → Server keeps the health check interval across a
// reload (a local preference), saves a geocoding change to the Server, and
// lists the runtime configuration the Server reports.
import { expect, test } from "playwright/test";
import { LoginPage } from "../../e2e-ported/pages/login.page";

test("the status line opens Processing, and Server settings save and show the Server's facts", async ({ page, request }) => {
  const username = process.env.PROBE_USERNAME!;
  const password = process.env.PROBE_PASSWORD!;
  const login = await request.post("/api/v1/auth/login", { data: { username, password } });
  const { token } = (await login.json()) as { token: string };
  const auth = { authorization: `Bearer ${token}` };
  const settings = async () => ((await (await request.get("/api/v1/settings/system", { headers: auth })).json()) as { geocoding: { language: string } });
  const runtime = (await (await request.get("/api/v1/settings/runtime-info", { headers: auth })).json()) as { environment: string; log_level: string };

  await new LoginPage(page).signIn(username, password);
  const nav = page.getByRole("navigation", { name: "Main", exact: true });
  const line = nav.getByRole("link", { name: /^(Up to date|Processing( \d+)? assets?|\d+ assets? needs? attention)$/ });
  await expect(line).toBeVisible({ timeout: 20_000 });
  await line.click();
  await expect(page).toHaveURL(/\/settings\/processing$/);

  await page.goto("/settings/server");
  const slider = page.getByRole("slider", { name: "Health check interval" });
  await expect(page.getByText("30.0 s", { exact: true })).toBeVisible();
  await slider.focus();
  await page.keyboard.press("ArrowRight");
  await expect(page.getByText("30.5 s", { exact: true })).toBeVisible();
  await page.reload();
  await expect(page.getByText("30.5 s", { exact: true })).toBeVisible();
  // Each section has its own Reset: the interval's is in its group.
  await page.getByRole("group", { name: "Health check interval" }).getByRole("button", { name: "Reset", exact: true }).click();
  await expect(page.getByText("30.0 s", { exact: true })).toBeVisible();

  const before = (await settings()).geocoding.language;
  const language = page.getByRole("textbox", { name: "Language", exact: true });
  await language.fill("fr");
  await page.getByRole("group", { name: "Reverse geocoding" }).getByRole("button", { name: "Save", exact: true }).click();
  await expect.poll(async () => (await settings()).geocoding.language).toBe("fr");
  await request.patch("/api/v1/settings/system", { headers: auth, data: { geocoding: { language: before } } });

  const facts = page.getByRole("list", { name: "Runtime configuration" });
  await expect(facts.getByRole("listitem").filter({ hasText: "Environment" })).toContainText(runtime.environment);
  await expect(facts.getByRole("listitem").filter({ hasText: "Log level" })).toContainText(runtime.log_level);
});
