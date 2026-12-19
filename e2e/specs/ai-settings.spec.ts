// Settings → AI shows the stored provider and model and asks the Server to
// validate them. The keyless Agent model fixture (tools/fakeollama) answers
// only its scenario prompts, so the Server's "Reply with OK only." check fails
// and the page shows the localized failure. With the Agent off (Save validates
// first only while it is on), a Lumen toggle saves. The seed's settings are
// put back through the API afterwards, since the fixture fails validation.
import { expect, test } from "../fixtures/test";
import { LoginPage } from "../pages/login.page";
import { api } from "../support/api";

type SystemSettings = { llm: { agent_enabled: boolean }; ml: { ocr_enabled: boolean } };

test("@settings AI settings validate the provider and save a Lumen toggle", async ({ page, workspace }) => {
  const settings = () => api<SystemSettings>("/api/v1/settings/system", { token: workspace.token });
  const before = await settings();
  try {
    await new LoginPage(page).signIn(workspace.username, workspace.password);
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
    await expect.poll(async () => (await settings()).ml.ocr_enabled).toBe(!before.ml.ocr_enabled);
  } finally {
    await api("/api/v1/settings/system", {
      method: "PATCH",
      token: workspace.token,
      body: JSON.stringify({
        llm: { agent_enabled: before.llm.agent_enabled },
        ml: { ocr_enabled: before.ml.ocr_enabled },
      }),
    });
  }
});
