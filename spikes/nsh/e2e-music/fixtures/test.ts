// The probe's workspace for the music spec: the probe admin, its Primary
// Repository, and a session token.
import { test as base, expect } from "playwright/test";

export type Workspace = { username: string; password: string; token: string; repositoryId: string };

export const test = base.extend<{ workspace: Workspace }>({
  workspace: async ({}, use) => {
    const origin = process.env.LUMILIO_E2E_BASE_URL!;
    const username = process.env.PROBE_USERNAME!;
    const password = process.env.PROBE_PASSWORD!;
    const login = await fetch(`${origin}/api/v1/auth/login`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ username, password }) });
    const { token } = (await login.json()) as { token: string };
    const targets = await fetch(`${origin}/api/v1/storage/targets`, { headers: { authorization: `Bearer ${token}` } });
    const primary = ((await targets.json()) as { targets?: { id: string; role: string }[] }).targets?.find((target) => target.role === "primary");
    if (!primary) throw new Error("the probe Server has no Primary Repository");
    await use({ username, password, token, repositoryId: primary.id });
  },
});

export { expect };
