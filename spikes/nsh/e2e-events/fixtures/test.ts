// The probe's stand-in for web/e2e/fixtures/test.ts for the Events spec: the
// probe admin, its Primary Repository, a session token, and as
// `authIsolationSource` a screenshot JPEG carrying a capture time and GPS
// (the pinned photograph's facts, written by support/exif.ts).
import { test as base, expect } from "playwright/test";
import { writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { withExif } from "../support/exif";
import { t } from "../support/i18n";

export type Workspace = { username: string; password: string; token: string; repositoryId: string; repositoryName: string; authIsolationSource: string };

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
    await painter.setContent('<body style="margin:0;background:#357"><p>lake cabin</p></body>');
    const jpeg = await painter.screenshot({ type: "jpeg" });
    await painter.close();
    const authIsolationSource = join(tmpdir(), `events-source-${Date.now()}.jpg`);
    writeFileSync(authIsolationSource, withExif(jpeg, { taken: "2025:06:12 10:00:00", latitude: 46.5, longitude: 7.9 }));
    await use({ username, password, token, repositoryId: primary.id, repositoryName: t("productTerms.primaryRepository"), authIsolationSource });
  },
});

export { expect };
