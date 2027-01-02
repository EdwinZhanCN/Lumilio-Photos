// Settings → AI shows the stored provider and model and asks the Server to
// validate them. The keyless Agent model fixture (tools/fakeollama) answers
// only its scenario prompts, so the Server's "Reply with OK only." check fails
// and the page shows the localized failure. What Lumi has read on the whole
// Server shows beside each capability, whose switch applies at once. The seed's
// settings are put back through the API afterwards.
import { expect, test } from "../fixtures/test";
import { LoginPage } from "../pages/login.page";
import { api } from "../support/api";
import { t } from "../support/i18n";

type SystemSettings = { ml: { ocr_enabled: boolean } };

test("@settings AI settings validate the provider, show what Lumi has read and apply a Lumen toggle", async ({ page, workspace }) => {
  const settings = () => api<SystemSettings>("/api/v1/settings/system", { token: workspace.token });
  const before = await settings();
  try {
    await new LoginPage(page).signIn(workspace.username, workspace.password);
    await page.goto("/settings/ai");
    await expect(page.getByRole("combobox", { name: t("settings.aiSettings.provider") })).toContainText(t("settings.aiSettings.providerOptions.ollama"));
    await expect(page.getByRole("textbox", { name: t("settings.aiSettings.modelName"), exact: true })).toHaveValue("lumilio-agent-e2e-v1");
    const validated = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/v1/settings/system/validate-llm");
    await page.getByRole("button", { name: t("settings.aiSettings.validate") }).click();
    expect((await validated).status()).toBe(400);
    await expect(page.getByText(t("settings.aiSettings.validationError"), { exact: true })).toBeVisible();

    // The stack has assets, so Image Semantic Analysis has something to count.
    const capabilities = page.getByRole("table", { name: t("settings.aiSettings.mlTitle") });
    await expect(capabilities.getByText(/^(All [\d,]+|[\d,]+ of [\d,]+)$/).first()).toBeVisible();
    await page.getByRole("switch", { name: t("settings.aiSettings.taskNames.ocr") }).click();
    await expect.poll(async () => (await settings()).ml.ocr_enabled).toBe(!before.ml.ocr_enabled);
  } finally {
    await api("/api/v1/settings/system", {
      method: "PATCH",
      token: workspace.token,
      body: JSON.stringify({
        ml: { ocr_enabled: before.ml.ocr_enabled },
      }),
    });
  }
});
