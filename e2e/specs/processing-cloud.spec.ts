// Settings → Processing lists one pipeline row per stage the Server reports,
// with its counts, and Diagnostics its queues; Settings → Cloud import lists
// the saved credentials (none on the E2E stack) and offers the Server's
// providers. Nothing is connected.
import { expect, test } from "../fixtures/test";
import { LoginPage } from "../pages/login.page";
import { api } from "../support/api";
import { t } from "../support/i18n";

const get = <T>(path: string, token: string) => api<T>(path, { token });

test("@settings Processing shows the Server's stages, and Cloud import its providers", async ({ page, workspace }) => {
  const bearer = workspace.token;
  const processing = await get<{ stages: { id: string; queued: number; failed: number }[] }>("/api/v1/admin/processing", bearer);
  const providers = await get<{ providers: { id: string; status: string }[] }>("/api/v1/cloud/providers", bearer);
  const credentials = await get<{ credentials?: unknown[] }>("/api/v1/cloud/credentials", bearer);

  await new LoginPage(page).signIn(workspace.username, workspace.password);
  await page.goto("/settings/processing");
  const pipeline = page.getByRole("table", { name: t("monitor.processing.pipeline.label") });
  await expect(pipeline.getByRole("row")).toHaveCount(processing.stages.length + 1);
  await expect(pipeline.getByRole("row").nth(1).getByRole("cell").nth(1)).toHaveText(String(processing.stages[0]!.queued));
  const failing = processing.stages.filter((stage) => stage.failed > 0).length;
  await expect(page.getByRole("button", { name: t("monitor.processing.retryAll") })).toHaveCount(failing ? processing.stages.filter((s) => s.failed > 0 && ["metadata", "thumbnails", "video", "analysis", "events", "places", "text_search"].includes(s.id)).length : 0);

  // Diagnostics: the delivery totals and one row per queue the Server reports.
  const diagnostics = await get<{ completed?: number; queues?: unknown[] }>("/api/v1/admin/processing/diagnostics", bearer);
  await page.getByRole("button", { name: t("monitor.processing.diagnostics.title"), exact: true }).click();
  const diagnosticsDialog = page.getByRole("dialog", { name: t("monitor.processing.diagnostics.title") });
  // The totals' labels are set in capitals and may be cut short; the label is
  // the full name.
  await expect(diagnosticsDialog.getByLabel(t("monitor.delivery.completed"))).toBeVisible();
  if ((diagnostics.queues ?? []).length > 0) await expect(diagnosticsDialog.getByRole("table").getByRole("row")).toHaveCount((diagnostics.queues ?? []).length + 1);
  else await expect(diagnosticsDialog.getByText(t("monitor.diagnostics.noQueues"))).toBeVisible();
  await diagnosticsDialog.getByRole("button", { name: t("common.close"), exact: true }).first().click();
  await expect(diagnosticsDialog).toBeHidden();

  // Within Settings, the section list takes you to Cloud import; a full page
  // load here would race the Processing page's own requests.
  await page.getByRole("link", { name: t("settings.nav.cloudImport"), exact: true }).filter({ visible: true }).first().click();
  await expect(page).toHaveURL(/\/settings\/cloud-import$/);
  if ((credentials.credentials ?? []).length === 0) await expect(page.getByText(t("settings.cloud.empty"), { exact: true })).toBeVisible();
  await page.getByRole("button", { name: t("settings.cloud.addCredential") }).click();
  const dialog = page.getByRole("dialog", { name: t("settings.cloud.providerTitle") });
  await expect(dialog.getByRole("button", { name: t("common.select") })).toHaveCount(providers.providers.length);
  if (providers.providers.some((p) => p.id === "icloud")) await expect(dialog.getByText(t("cloudProvider.icloud.title"), { exact: true })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
});
