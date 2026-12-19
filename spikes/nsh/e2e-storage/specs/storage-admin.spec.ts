// Ported from web/e2e/specs/storage-admin.spec.ts for frontend/. The flow and
// every check are the frozen test's. Changes (plan parity log, Phase 4):
// - fields are found by role and name ("E2E parity rules");
// - a Repository row is `getByTestId("repository-row-<id>")`: nsh sets
//   `data-testid` but no custom attribute such as `data-repository-id`;
// - the probe stack has no Compose workspace: the token comes from a login,
//   the username is the probe admin's, the container is checked with
//   `podman exec`, and the scan fixture is a screenshot JPEG copied in with
//   `podman cp`.
import { execFileSync, spawnSync } from "node:child_process";
import { writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { Locator, Page } from "playwright/test";
import { expect, test } from "../fixtures/test";
import { LoginPage } from "../pages/login.page";
import { t } from "../support/i18n";
import type { components } from "../../../../web/src/lib/http-commons/schema.d.ts";

type StorageView = components["schemas"]["StorageViewResponseDTO"];
type StorageRepositoryView = components["schemas"]["StorageRepositoryViewDTO"];
type CreateRepositoryResponse = components["schemas"]["CreateRepositoryResponseDTO"];
type ScanAccepted = components["schemas"]["RepositoryScanQueuedDTO"];
type ScanRun = components["schemas"]["RepositoryScanRunDTO"];
type AssetList = components["schemas"]["QueryAssetsResponseDTO"];

// Explicit terminal states from RepositoryScanRunDTO: a missing or unknown
// status must never accidentally satisfy the completion wait.
const TERMINAL_SCAN_STATUSES = new Set<NonNullable<ScanRun["status"]>>([
  "completed",
  "offline",
  "failed",
  "cancelled",
]);

// Scan and ingestion run on the server's River workers. On a low-power E2E
// host (Intel N100) a lifecycle scan plus a manual scan of one file can take
// well over the default expect timeout, so server-processing outcomes poll
// the API with this explicit bound instead.
const SERVER_PROCESSING_TIMEOUT = 90_000;

let probeToken = "";
async function api<T>(path: string, init: { token?: string; method?: string; body?: string } = {}): Promise<T> {
  const response = await fetch(`${process.env.LUMILIO_E2E_BASE_URL}${path}`, {
    method: init.method ?? "GET",
    headers: { authorization: `Bearer ${init.token ?? probeToken}`, ...(init.body ? { "content-type": "application/json" } : {}) },
    body: init.body,
  });
  if (!response.ok) throw new Error(`${path}: ${response.status} ${await response.text()}`);
  return (await response.json()) as T;
}

async function storageRepository(token: string, id: string): Promise<StorageRepositoryView> {
  const view = await api<StorageView>("/api/v1/storage/view", { token });
  const repository = view.repositories?.find((candidate) => candidate.id === id);
  if (!repository) throw new Error(`storage view does not list repository ${id}`);
  return repository;
}

function containerDirectoryExists(path: string): boolean {
  // Storage is a named volume inside the container, so ask the container.
  const result = spawnSync("podman", ["exec", process.env.PROBE_CONTAINER!, "test", "-d", path], { stdio: "ignore" });
  if (result.error) throw result.error;
  return result.status === 0;
}

/** A Repository's row in its Storage Location's table, found by id. */
function repositoryRow(page: Page, repositoryId: string): Locator {
  return page.getByTestId(`repository-row-${repositoryId}`);
}

/** The row cell under the column whose header is `headerKey`. */
async function cellUnder(page: Page, row: Locator, headerKey: string): Promise<Locator> {
  const table = page.getByRole("table").filter({ has: row });
  const headers = await table.getByRole("columnheader").allTextContents();
  const index = headers.findIndex((header) => header.trim() === t(headerKey));
  expect(index, `column ${headerKey}`).toBeGreaterThanOrEqual(0);
  return row.getByRole("cell").nth(index);
}

/** A cell's visible text; a narrow layout repeats the column name inside it. */
function expectCellText(cell: Locator, text: string) {
  return expect(cell).toHaveText(text, { useInnerText: true });
}

test("@smoke administrator adds a Repository and scans it from Storage", async ({
  page,
  browser,
  workspace: probe,
}) => {
  test.setTimeout(300_000);
  const login = await fetch(`${process.env.LUMILIO_E2E_BASE_URL}/api/v1/auth/login`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ username: probe.username, password: probe.password }),
  });
  probeToken = ((await login.json()) as { token: string }).token;
  const workspace = { ...probe, token: probeToken };
  // The attempt username is unique per test/repeat/retry, so the Repository
  // name and its folder cannot collide across reruns or parallel agents.
  const repositoryName = `Storage Admin ${workspace.username}`;
  const scanFilename = `e2e-storage-admin-${workspace.username}.jpg`;

  await new LoginPage(page).signIn(workspace.username, workspace.password);
  await page.goto("/storage");
  await expect(
    page.getByRole("heading", { name: t("storagePanel.title"), exact: true }),
  ).toBeVisible();

  // Add Repository wizard: Details → Storage Location → layout → Review.
  await page
    .getByRole("button", { name: t("storagePanel.action.addRepository"), exact: true })
    .click();
  await page
    .getByRole("textbox", { name: t("manage.repositories.createNameLabel"), exact: true })
    .fill(repositoryName);
  const next = page.getByRole("button", { name: t("common.next"), exact: true });
  await next.click();
  // The default Storage Location is preselected once the locations load.
  await expect(
    page
      .getByRole("radiogroup", { name: t("manage.repositories.storageLocationLabel") })
      .getByRole("radio", { checked: true }),
  ).toHaveCount(1);
  await next.click();
  await next.click();

  const created = page.waitForResponse(
    (response) =>
      response.request().method() === "POST" &&
      new URL(response.url()).pathname === "/api/v1/storage/repositories",
  );
  await page
    .getByRole("button", { name: t("manage.repositories.createSubmit"), exact: true })
    .click();
  const createResponse = await created;
  expect(createResponse.ok()).toBe(true);
  const { repository } = (await createResponse.json()) as CreateRepositoryResponse;
  expect(repository?.id).toBeTruthy();
  expect(repository?.path).toBeTruthy();
  const repositoryId = repository!.id!;
  const repositoryPath = repository!.path!;
  expect(repository).toMatchObject({ name: repositoryName, role: "regular", is_primary: false });

  // The Server created the Repository folder inside its Storage Location.
  expect(containerDirectoryExists(repositoryPath)).toBe(true);

  // Listed as a regular, reachable Repository with no assets yet.
  const listed = await storageRepository(workspace.token, repositoryId);
  expect(listed).toMatchObject({
    name: repositoryName,
    role: "regular",
    reachability: "active",
  });
  // A counted empty Repository reports 0; an absent count means the Server
  // could not count its assets.
  expect(listed.asset_count).toBe(0);
  expect(listed.storage_location_id).toBe(repository!.storage_location_id);

  const row = repositoryRow(page, repositoryId);
  await expect(row).toBeVisible();
  await expectCellText(await cellUnder(page, row, "storagePanel.column.assets"), "0");

  // Creation may start a lifecycle scan. Let it finish before the fixture
  // lands so the manual scan below is the one that must observe the file.
  await expect(async () => {
    const current = await storageRepository(workspace.token, repositoryId);
    expect(current.activity ?? "idle").toBe("idle");
  }).toPass({ timeout: SERVER_PROCESSING_TIMEOUT });
  // A Repository in its normal state carries no state badge.
  await expect(row.getByText(t("storagePanel.state.available"), { exact: true })).toHaveCount(0);

  const painter = await browser.newPage();
  await painter.setContent(`<body style="margin:0;background:#a53"><p>${scanFilename}</p></body>`);
  const local = join(tmpdir(), scanFilename);
  writeFileSync(local, await painter.screenshot({ type: "jpeg" }));
  await painter.close();
  execFileSync("podman", ["cp", local, `${process.env.PROBE_CONTAINER}:${repositoryPath}/${scanFilename}`]);

  const scanFromRowMenu = async () => {
    const queued = page.waitForResponse(
      (response) =>
        response.request().method() === "POST" &&
        new URL(response.url()).pathname ===
          `/api/v1/storage/repositories/${repositoryId}/verifications`,
    );
    const trigger = row.getByRole("button", {
      name: t("storagePanel.actionsFor", { name: repositoryName }),
      exact: true,
    });
    const scanNow = page.getByRole("menuitem", {
      name: t("storagePanel.action.scan"),
      exact: true,
    });
    // The anchored menu closes on any scroll. Playwright scrolls the trigger
    // into view as part of the click, and that scroll event can land after
    // the menu opened, so scroll first and reopen until the menu stays open.
    await trigger.scrollIntoViewIfNeeded();
    await expect(async () => {
      if ((await trigger.getAttribute("aria-expanded")) !== "true") await trigger.click();
      await expect(scanNow).toBeVisible({ timeout: 2_000 });
    }).toPass({ timeout: 15_000 });
    await scanNow.click();
    const response = await queued;
    expect(response.ok()).toBe(true);
    const receipt = (await response.json()) as ScanAccepted;
    expect(receipt.repository_id).toBe(repositoryId);
    expect(receipt.operation_id).toBeTruthy();
    return receipt;
  };
  const waitForTerminalScan = async (operationId: string) => {
    let run: ScanRun | undefined;
    await expect(async () => {
      run = await api<ScanRun>(
        `/api/v1/storage/repositories/${repositoryId}/verifications/${operationId}`,
        { token: workspace.token },
      );
      expect(run.status && TERMINAL_SCAN_STATUSES.has(run.status)).toBe(true);
    }).toPass({ timeout: SERVER_PROCESSING_TIMEOUT });
    return run!;
  };

  let receipt = await scanFromRowMenu();
  let run = await waitForTerminalScan(receipt.operation_id!);
  // A coalesced receipt joined a queued run whose trigger may predate the copied
  // file; request one fresh manual scan once that run is terminal.
  if (receipt.coalesced) {
    receipt = await scanFromRowMenu();
    run = await waitForTerminalScan(receipt.operation_id!);
  }

  expect(run).toMatchObject({
    operation_id: receipt.operation_id,
    repository_id: repositoryId,
    mode: "manual",
    requested_by: workspace.username,
    status: "completed",
  });
  expect(run.seen ?? 0).toBeGreaterThanOrEqual(1);
  expect(run.errors ?? 0).toBe(0);

  // The scan ingested exactly the copied file into this Repository.
  await expect(async () => {
    const assets = await api<AssetList>("/api/v1/assets/list", {
      method: "POST",
      token: workspace.token,
      body: JSON.stringify({
        query: scanFilename,
        search_type: "filename",
        filter: { repository_id: repositoryId },
        pagination: { limit: 10, offset: 0 },
        stack_mode: "expanded",
      }),
    });
    expect(assets.items ?? []).toHaveLength(1);
  }).toPass({ timeout: SERVER_PROCESSING_TIMEOUT });

  // A watcher scan may follow the manual scan while ingestion runs. Verify
  // the Storage projection against the operation it actually reports, not
  // against an assumption that our manual receipt remains the latest.
  await expect(async () => {
    const current = await storageRepository(workspace.token, repositoryId);
    expect(current.verification?.operation_id).toBeTruthy();
    const projectedRun = await api<ScanRun>(
      `/api/v1/storage/repositories/${repositoryId}/verifications/${current.verification!.operation_id}`,
      { token: workspace.token },
    );
    expect(projectedRun.status).toBe("completed");
    expect(current.verification?.status).toBe(projectedRun.status);
    expect(current.activity ?? "idle").toBe("idle");
  }).toPass({ timeout: SERVER_PROCESSING_TIMEOUT });
  // ...and counts the ingested asset. Ingestion is already proven above, so
  // this is a read-model fact, not a processing wait.
  await expect
    .poll(async () => (await storageRepository(workspace.token, repositoryId)).asset_count, {
      timeout: 30_000,
    })
    .toBe(1);

  // The page reads the same facts after a fresh load.
  await page.reload();
  await expect(row).toBeVisible();
  // The last scan is shown as a time, no longer "Never".
  await expect(await cellUnder(page, row, "storagePanel.column.lastScan")).not.toHaveText(
    t("storagePanel.lastScan.never"),
    { useInnerText: true },
  );
  await expectCellText(await cellUnder(page, row, "storagePanel.column.assets"), "1");
});
