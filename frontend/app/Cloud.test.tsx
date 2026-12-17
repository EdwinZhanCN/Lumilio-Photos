// Cloud import settings against stubbed facts: a saved credential shows its
// state and disconnects after confirming; adding an iCloud credential posts
// the provider's fields, then answers the verification challenge the Server
// asks for. Provider words are the Server's keys, shown through the catalog.
import { expect, open, test } from "nsh/test";

const base = "*";
const locks = { handlers: { "locks.acquire": "1", "locks.release": null } };
type Options = NonNullable<Parameters<typeof open>[1]>;
async function openApp(options: Options) {
  try {
    return await open("./App.tsx", { ...options, host: locks });
  } catch (error) {
    if ((error as { code?: string }).code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    return await open("./App.tsx", options);
  }
}
const admin = { user_id: 1, username: "admin", display_name: "", role: "admin", is_active: true, permissions: [], created_at: "2025-01-01T00:00:00Z", updated_at: "" };
const icloud = {
  id: "icloud",
  title: "cloudProvider.icloud.title",
  description: "cloudProvider.icloud.description",
  security_note: "cloudProvider.icloud.securityNote",
  status: "enabled",
  form_fields: [
    { name: "username", label: "cloudProvider.icloud.field.username", type: "text", required: true },
    { name: "password", label: "cloudProvider.icloud.field.password", type: "password", required: true },
  ],
};
const saved = { id: "c1", display_name: "Family", provider: "icloud", provider_title: "cloudProvider.icloud.title", masked_identity: "f***@example.com", status: "connected" };
const challenge = {
  title: "cloudProvider.icloud.challenge.sms.title",
  description: "cloudProvider.icloud.challenge.sms.description",
  params: { phone: "•••• 42" },
  fields: [{ name: "code", label: "cloudProvider.icloud.challenge.field.code", type: "text", required: true }],
};

test("a credential disconnects, and a new one is added through its challenge", async () => {
  const calls: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: { body: admin },
      [`GET ${base}/api/v1/cloud/providers`]: { body: { providers: [icloud] } },
      [`GET ${base}/api/v1/cloud/credentials`]: { body: { credentials: [saved] } },
      [`POST ${base}/api/v1/cloud/credentials/c1/disconnect`]: () => {
        calls.push("disconnect");
        return { body: { ...saved, status: "disabled" } };
      },
      [`POST ${base}/api/v1/cloud/credentials`]: (request: { body?: string | null }) => {
        calls.push(`create ${request.body}`);
        return { body: { credential: { ...saved, id: "c2", display_name: "Mine", status: "pending_challenge" }, auth_status: "challenge_required", challenge } };
      },
      [`POST ${base}/api/v1/cloud/credentials/c2/auth-challenge`]: (request: { body?: string | null }) => {
        calls.push(`verify ${request.body}`);
        return { body: { credential: { ...saved, id: "c2", display_name: "Mine" }, auth_status: "connected" } };
      },
    },
  });
  await app.press("label:Settings");
  await app.press("label:Cloud import");
  await app.waitFor("text:Family");
  await app.waitFor("text:f***@example.com");
  await app.waitFor("text:Connected");
  await app.press("label:Disconnect");
  await app.press("role:alertdialog >> label:Disconnect Family");
  await app.waitUntil(() => calls.includes("disconnect"));
  await app.waitFor("text:Cloud credential disconnected.");

  await app.press("label:Add credential");
  await app.waitFor("text:Import originals from iCloud Photos.");
  await app.press("role:dialog >> label:Select");
  await app.waitFor("text:Add iCloud credential");
  expect(app.enabled("label:Connect credential")).toBe(false);
  await app.type("label:Label", "Mine");
  await app.type("label:Apple ID", "me@example.com");
  await app.type("label:Password", "secret");
  await app.press("label:Connect credential");
  await app.waitUntil(() => calls.some((call) => call.startsWith("create")));
  expect(calls.find((call) => call.startsWith("create"))).toBe('create {"display_name":"Mine","provider":"icloud","inputs":{"username":"me@example.com","password":"secret"}}');
  await app.waitFor("text:Enter the verification code sent to •••• 42.");
  await app.type("label:Verification code", "123456");
  await app.press("label:Verify");
  await app.waitUntil(() => calls.some((call) => call.startsWith("verify")));
  expect(calls.find((call) => call.startsWith("verify"))).toBe('verify {"inputs":{"code":"123456"}}');
  await app.waitFor("text:Cloud credential verified.");
});
