// Ported from web/e2e/specs/scan.spec.ts for frontend/. The verification
// flow, its checks and the UI step are the frozen test's. Changes, for the
// probe stack: the Primary Repository instead of a Compose workspace one, and
// the fixture file is a screenshot JPEG copied into the Repository's folder in
// the probe's container (`podman cp`) instead of the workspace's scan fixture.
import { execFileSync } from "node:child_process";
import { writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { expect, test } from "../fixtures/test";
import { GalleryPage } from "../pages/gallery.page";
import { LoginPage } from "../pages/login.page";
import { t } from "../support/i18n";

const ACTIVE_VERIFICATION_STATUSES = new Set(["queued", "walking", "sweeping"]);

test("@smoke administrator scans a real repository file and sees it", async ({ page, browser, request, workspace }) => {
  test.setTimeout(240_000);
  const login = await request.post("/api/v1/auth/login", { data: { username: workspace.username, password: workspace.password } });
  const token = ((await login.json()) as { token: string }).token;
  const auth = { authorization: `Bearer ${token}` };
  const api = async <T>(path: string, method = "GET", data?: unknown): Promise<T> => {
    const response = await request.fetch(path, { method, headers: auth, data });
    expect(response.ok(), `${path}: ${await response.text()}`).toBe(true);
    return (await response.json()) as T;
  };
  const targets = await api<{ targets?: { id?: string; role?: string }[] }>("/api/v1/storage/targets");
  const repositoryId = targets.targets?.find((target) => target.role === "primary")?.id;
  const diagnostics = await api<{ items?: { target_type?: string; target_id?: string; path?: string }[] }>("/api/v1/storage/diagnostics");
  const repositoryPath = diagnostics.items?.find((item) => item.target_type === "repository" && item.target_id === repositoryId)?.path;
  expect(repositoryPath).toBeTruthy();

  const scanFilename = `scan-probe-${Date.now()}.jpg`;
  const painter = await browser.newPage();
  await painter.setContent(`<body style="margin:0;background:#357"><p>${scanFilename}</p></body>`);
  const local = join(tmpdir(), scanFilename);
  writeFileSync(local, await painter.screenshot({ type: "jpeg" }));
  await painter.close();
  execFileSync("podman", ["cp", local, `${process.env.PROBE_CONTAINER}:${repositoryPath}/${scanFilename}`]);

  await expect(async () => {
    const view = await api<{ repositories?: { id?: string; activity?: string }[] }>("/api/v1/storage/view");
    expect(view.repositories?.find(({ id }) => id === repositoryId)?.activity).toBe("idle");
  }).toPass({ timeout: 90_000 });

  const requestScan = () => api<{ operation_id?: string; coalesced?: boolean }>(`/api/v1/storage/repositories/${repositoryId}/verifications`, "POST");
  const waitForTerminalScan = async (operationID: string) => {
    let run: { status: string; seen?: number } | undefined;
    await expect(async () => {
      run = await api(`/api/v1/storage/repositories/${repositoryId}/verifications/${operationID}`);
      expect(ACTIVE_VERIFICATION_STATUSES.has(run!.status)).toBe(false);
    }).toPass({ timeout: 90_000 });
    if (!run) throw new Error(`verification ${operationID} was never read`);
    return run;
  };
  let queued = await requestScan();
  expect(queued.operation_id).toBeTruthy();
  let run = await waitForTerminalScan(queued.operation_id!);
  if (queued.coalesced) {
    queued = await requestScan();
    run = await waitForTerminalScan(queued.operation_id!);
  }
  expect(run.status).toBe("completed");
  expect(run.seen ?? 0).toBeGreaterThan(0);
  await expect(async () => {
    const assets = await api<{ items?: unknown[] }>("/api/v1/assets/list", "POST", {
      query: scanFilename,
      search_type: "filename",
      filter: { repository_id: repositoryId },
      pagination: { limit: 10, offset: 0 },
      stack_mode: "expanded",
    });
    expect(assets.items ?? []).toHaveLength(1);
  }).toPass({ timeout: 90_000 });

  await new LoginPage(page).signIn(workspace.username, workspace.password);
  await new GalleryPage(page).scopeTo(t("productTerms.primaryRepository"));
  await expect(page.getByLabel(new RegExp(scanFilename, "i"))).toBeVisible({ timeout: 60_000 });
});
