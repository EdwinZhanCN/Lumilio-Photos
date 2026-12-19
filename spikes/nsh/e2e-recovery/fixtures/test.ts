// The probe's workspace for storage-recovery: the probe admin, a regular
// Repository made through the API, and a scan fixture placed in it (web/'s
// fixture provisions the same on the Compose stack).
import { test as base, expect } from "playwright/test";
import { writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { placeScanFixture } from "../support/workspace";

export type Workspace = { username: string; password: string; token: string; repositoryId: string; repositoryName: string; scanFilename: string };

export const test = base.extend<{ workspace: Workspace }>({
  workspace: async ({ browser }, use) => {
    const origin = process.env.LUMILIO_E2E_BASE_URL!;
    const username = process.env.PROBE_USERNAME!;
    const password = process.env.PROBE_PASSWORD!;
    const login = await fetch(`${origin}/api/v1/auth/login`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ username, password }) });
    const { token } = (await login.json()) as { token: string };
    const stamp = Date.now().toString(36);
    const repositoryName = `Recovery ${stamp}`;
    const created = await fetch(`${origin}/api/v1/storage/repositories`, {
      method: "POST",
      headers: { "content-type": "application/json", authorization: `Bearer ${token}` },
      body: JSON.stringify({ name: repositoryName, directory_name: `Recovery-${stamp}`, storage_strategy: "flat" }),
    });
    if (!created.ok) throw new Error(`repository: ${created.status} ${await created.text()}`);
    const { repository } = (await created.json()) as { repository: { id: string; path: string } };
    const scanFilename = `recovery-${stamp}.jpg`;
    const painter = await browser.newPage();
    await painter.setContent(`<body style="margin:0;background:#468"><p>${scanFilename}</p></body>`);
    const source = join(tmpdir(), `source-${scanFilename}`);
    writeFileSync(source, await painter.screenshot({ type: "jpeg" }));
    await painter.close();
    placeScanFixture(repository, source, scanFilename);
    process.env.PROBE_SCAN_SOURCE = source;
    await use({ username, password, token, repositoryId: repository.id, repositoryName, scanFilename });
  },
});

export { expect };
