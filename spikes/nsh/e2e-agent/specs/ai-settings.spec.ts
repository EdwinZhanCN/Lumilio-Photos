// A probe-stack check, not a frozen spec: on the ML probe (fakeollama as the
// Agent's provider), Settings → AI shows the stored provider and model and
// asks the Server to validate them; fakeollama answers only its scenario
// prompts, so the Server's "Reply with OK only." check fails, as it does for
// web/, and the page shows the localized failure. With the Agent off (Save
// validates first only while it is on), a Lumen toggle saves.
import { expect, test } from "playwright/test";
import { LoginPage } from "../pages/login.page";

test("AI settings validate the provider and save a Lumen toggle", async ({ page }) => {
  const origin = process.env.LUMILIO_E2E_BASE_URL!;
  const login = await fetch(`${origin}/api/v1/auth/login`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ username: process.env.PROBE_USERNAME, password: process.env.PROBE_PASSWORD }) });
  const { token } = (await login.json()) as { token: string };
  const settings = async () => ((await (await fetch(`${origin}/api/v1/settings/system`, { headers: { authorization: `Bearer ${token}` } })).json()) as { ml: { ocr_enabled: boolean } });
  const before = (await settings()).ml.ocr_enabled;
  await new LoginPage(page).signIn(process.env.PROBE_USERNAME!, process.env.PROBE_PASSWORD!);
  await page.goto("/settings/ai");
  await expect(page.getByRole("combobox", { name: "Provider" })).toContainText("Ollama");
  await expect(page.getByRole("textbox", { name: "Model name", exact: true })).toHaveValue("lumilio-agent-e2e-v1");
  const validated = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/v1/settings/system/validate-llm");
  await page.getByRole("button", { name: "Validate connection" }).click();
  expect((await validated).status()).toBe(400);
  await expect(page.getByText("Failed to validate LLM configuration.", { exact: true })).toBeVisible();

  await page.getByRole("switch", { name: "Enable Lumilio Agent" }).click();
  await page.getByRole("switch", { name: "OCR Text Recognition" }).click();
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect.poll(async () => (await settings()).ml.ocr_enabled).toBe(!before);
  // Back as the probe set them (through the API: the fixture fails validation).
  await fetch(`${origin}/api/v1/settings/system`, {
    method: "PATCH",
    headers: { authorization: `Bearer ${token}`, "content-type": "application/json" },
    body: JSON.stringify({ llm: { agent_enabled: true }, ml: { ocr_enabled: before } }),
  });
});
