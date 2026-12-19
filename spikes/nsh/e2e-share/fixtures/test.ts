// The probe's stand-in for web/e2e/fixtures/test.ts: the probe admin, the
// Primary Repository as the workspace Repository, a session token from a
// login, and a screenshot JPEG as the upload source.
import { test as base, expect } from "playwright/test";
import { writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { t } from "../support/i18n";

export type Workspace = { username: string; password: string; token: string; repositoryId: string; repositoryName: string; uploadSource: string };

export const test = base.extend<{ workspace: Workspace }>({
  workspace: async ({ browser }, use) => {
    const origin = process.env.LUMILIO_E2E_BASE_URL!;
    const username = process.env.PROBE_USERNAME!;
    const password = process.env.PROBE_PASSWORD!;
    const login = await fetch(`${origin}/api/v1/auth/login`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ username, password }) });
    const { token } = (await login.json()) as { token: string };
    const targets = await fetch(`${origin}/api/v1/storage/targets`, { headers: { authorization: `Bearer ${token}` } });
    const primary = ((await targets.json()) as { targets?: { id: string; role: string }[] }).targets?.find((target) => target.role === "primary");
    if (!primary) throw new Error("the probe Server has no Primary Repository");
    const painter = await browser.newPage();
    await painter.setContent(`<body style="margin:0;background:#a53"><p>share ${Date.now()}</p></body>`);
    const uploadSource = join(tmpdir(), `share-source-${Date.now()}.jpg`);
    writeFileSync(uploadSource, await painter.screenshot({ type: "jpeg" }));
    await painter.close();
    await use({ username, password, token, repositoryId: primary.id, repositoryName: t("productTerms.primaryRepository"), uploadSource });
  },
});

export { expect };
