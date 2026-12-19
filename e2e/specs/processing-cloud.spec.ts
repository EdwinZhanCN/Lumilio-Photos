// Settings → Processing lists one pipeline row per stage the Server reports,
// with its counts, and Diagnostics its queues; Settings → Cloud import lists
// the saved credentials (none on the E2E stack) and offers the Server's
// providers. Nothing is connected.
import { expect, test } from "../fixtures/test";
import { LoginPage } from "../pages/login.page";
import { api } from "../support/api";

const get = <T>(path: string, token: string) => api<T>(path, { token });

test("@settings Processing shows the Server's stages, and Cloud import its providers", async ({ page, workspace }) => {
  const bearer = workspace.token;
  const processing = await get<{ stages: { id: string; queued: number; failed: number }[] }>("/api/v1/admin/processing", bearer);
  const providers = await get<{ providers: { id: string; status: string }[] }>("/api/v1/cloud/providers", bearer);
  const credentials = await get<{ credentials?: unknown[] }>("/api/v1/cloud/credentials", bearer);

  await new LoginPage(page).signIn(workspace.username, workspace.password);
  await page.goto("/settings/processing");
  const pipeline = page.getByRole("table", { name: "Pipeline" });
  await expect(pipeline.getByRole("row")).toHaveCount(processing.stages.length + 1);
  await expect(pipeline.getByRole("row").nth(1).getByRole("cell").nth(1)).toHaveText(String(processing.stages[0]!.queued));
  const failing = processing.stages.filter((stage) => stage.failed > 0).length;
  await expect(page.getByRole("button", { name: "Retry all" })).toHaveCount(failing ? processing.stages.filter((s) => s.failed > 0 && ["metadata", "thumbnails", "video", "analysis", "events", "places", "text_search"].includes(s.id)).length : 0);

  // Diagnostics: the delivery totals and one row per queue the Server reports.
  const diagnostics = await get<{ completed?: number; queues?: unknown[] }>("/api/v1/admin/processing/diagnostics", bearer);
  await page.getByRole("button", { name: "Diagnostics", exact: true }).click();
  const diagnosticsDialog = page.getByRole("dialog", { name: "Diagnostics" });
  await expect(diagnosticsDialog.getByText("Completed deliveries", { exact: true })).toBeVisible();
  if ((diagnostics.queues ?? []).length > 0) await expect(diagnosticsDialog.getByRole("table", { name: "Queue" }).getByRole("row")).toHaveCount((diagnostics.queues ?? []).length + 1);
  else await expect(diagnosticsDialog.getByText("No background queues have recorded work yet.")).toBeVisible();
  await diagnosticsDialog.getByRole("button", { name: "Close", exact: true }).click();

  await page.goto("/settings/cloud-import");
  if ((credentials.credentials ?? []).length === 0) await expect(page.getByText("No cloud credentials are configured.", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Add credential" }).click();
  const dialog = page.getByRole("dialog", { name: "Choose provider" });
  await expect(dialog.getByRole("button", { name: "Select" })).toHaveCount(providers.providers.length);
  if (providers.providers.some((p) => p.id === "icloud")) await expect(dialog.getByText("iCloud", { exact: true })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
});
