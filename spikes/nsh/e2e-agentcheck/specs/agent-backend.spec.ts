// A probe-stack check, not a frozen spec: with PROBE_ML=1 the Agent model
// fixture answers the Server's keyless SSE chat as on the E2E stack.
import { expect, test } from "playwright/test";

test("the Agent backend streams the fixture's plain answer", async () => {
  const origin = process.env.LUMILIO_E2E_BASE_URL!;
  const login = await fetch(`${origin}/api/v1/auth/login`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ username: process.env.PROBE_USERNAME, password: process.env.PROBE_PASSWORD }) });
  const { token } = (await login.json()) as { token: string };
  const auth = { authorization: `Bearer ${token}` };
  await expect.poll(async () => ((await (await fetch(`${origin}/api/v1/capabilities`, { headers: auth })).json()) as { llm?: { availability?: string } }).llm?.availability, { timeout: 30_000 }).toBe("ready");
  const chat = await fetch(`${origin}/api/v1/agent/chat`, {
    method: "POST",
    headers: { ...auth, "content-type": "application/json" },
    body: JSON.stringify({ mode: "free", query: `LUMILIO_E2E_SCENARIO:${JSON.stringify({ name: "plain" })}` }),
  });
  expect(chat.status).toBe(200);
  expect(chat.headers.get("content-type")).toContain("text/event-stream");
  const text = await chat.text();
  // The answer streams in chunks: join the message events' outputs.
  const output = [...text.matchAll(/^event: message\ndata: (.*)$/gm)].map(([, data]) => (JSON.parse(data!) as { output?: string }).output ?? "").join("");
  expect(output).toBe("Deterministic Agent runtime response.");
});
