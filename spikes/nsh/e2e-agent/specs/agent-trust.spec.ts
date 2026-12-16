// Ported from web/e2e/specs/agent-trust.spec.ts for frontend/. The flow and
// checks are the frozen test's (its own stubbed Agent routes). Parity
// changes: pages/agent.page.ts's textbox prompt, and the receipt read in the
// panel's polite live region (statusRegion), as in the agent-runtime port.
import type { Route } from "playwright/test";
import { test, expect } from "../fixtures/test";
import { AgentIsland, statusRegion } from "../pages/agent.page";
import { LoginPage } from "../pages/login.page";
import { t } from "../support/i18n";

const json = (route: Route, body: unknown) =>
  route.fulfill({
    status: 200,
    contentType: "application/json",
    body: JSON.stringify(body),
  });

const sse = (...events: { event: string; data: unknown }[]) =>
  `${events.map(({ event, data }) => `event: ${event}\ndata: ${JSON.stringify(data)}\n`).join("\n")}\n`;

test("@agent-trust Lumilio Agent exposes scope and waits for an effect receipt", async ({
  page,
  workspace,
}) => {
  test.setTimeout(60_000);

  await page.route("**/api/v1/capabilities", (route) =>
    json(route, {
      ml: {
        discovered_node_count: 0,
        active_node_count: 0,
        tasks: {
          semantic_image_embed: { enabled: false, available: false },
          semantic_text_embed: { enabled: false, available: false },
          bioclip_classify: { enabled: false, available: false },
          ocr: { enabled: false, available: false },
          face_recognition: { enabled: false, available: false },
        },
      },
      llm: {
        availability: "ready",
        agent_enabled: true,
        configured: true,
        provider: "deterministic-e2e",
        model_name: "agent-trust-harness",
      },
    }),
  );
  await page.route("**/api/v1/agent/pins", (route) => json(route, []));
  await page.route("**/api/v1/albums?*", (route) =>
    json(route, {
      albums: [{ album_id: 42, album_name: "Trust Review" }],
      total: 1,
    }),
  );

  let chatRequest: Record<string, unknown> | undefined;
  await page.route(/\/api\/v1\/agent\/chat$/, async (route) => {
    chatRequest = route.request().postDataJSON() as Record<string, unknown>;
    await route.fulfill({
      status: 200,
      contentType: "text/event-stream",
      headers: { "cache-control": "no-cache" },
      body: sse(
        {
          event: "session_info",
          data: {
            thread_id: "trust-thread",
            run_id: "trust-run-1",
            dropped_mentions: [
              { type: "album", id: "42", label: "Trust Review", reason: "stale_binding" },
            ],
          },
        },
        { event: "run_status", data: { run_id: "trust-run-1", status: "running" } },
        { event: "message", data: { output: "I prepared a safe album update." } },
        {
          event: "action",
          data: {
            action: {
              interrupted: {
                InterruptContexts: [
                  {
                    ID: "trust-interrupt",
                    IsRootCause: true,
                    Info: {
                      effect_id: "trust-effect",
                      action: "add_to_album",
                      count: 2,
                      message: "Add 2 photos to Trust Review?",
                    },
                  },
                ],
              },
            },
          },
        },
        {
          event: "run_status",
          data: { run_id: "trust-run-1", status: "awaiting_confirmation" },
        },
        { event: "done", data: {} },
      ),
    });
  });

  let releaseResume: (() => void) | undefined;
  const resumeGate = new Promise<void>((resolve) => {
    releaseResume = resolve;
  });
  let markResumeStarted: (() => void) | undefined;
  const resumeStarted = new Promise<void>((resolve) => {
    markResumeStarted = resolve;
  });
  await page.route(/\/api\/v1\/agent\/chat\/resume$/, async (route) => {
    markResumeStarted?.();
    await resumeGate;
    await route.fulfill({
      status: 200,
      contentType: "text/event-stream",
      headers: { "cache-control": "no-cache" },
      body: sse(
        {
          event: "session_info",
          data: { thread_id: "trust-thread", run_id: "trust-run-2", dropped_mentions: [] },
        },
        { event: "run_status", data: { run_id: "trust-run-2", status: "running" } },
        {
          event: "side_event",
          data: {
            type: "effect_receipt",
            timestamp: 1,
            tool: { name: "add_to_album", executionId: "trust-effect" },
            execution: { status: "success" },
            receipt: {
              effect_id: "trust-effect",
              tool_name: "add_to_album",
              status: "committed",
              count: 2,
              message: "Added 2 photos to Trust Review.",
            },
          },
        },
        // The resumed turn answers after its receipt, as the runtime does, so
        // the island settles on a trace that continues in the panel.
        { event: "message", data: { output: "The album update is recorded." } },
        { event: "run_status", data: { run_id: "trust-run-2", status: "completed" } },
        { event: "done", data: {} },
      ),
    });
  });

  await new LoginPage(page).signIn(workspace.username, workspace.password);
  const island = new AgentIsland(page);
  await island.activate();

  // The turn's scope is picked in the island: a `/` mode and an `@` mention.
  const organize = t("lumilio.quickActions.organize.label");
  const modes = await island.openPicker("/");
  await modes
    .getByRole("option")
    .filter({ hasText: `/${organize}` })
    .click();
  const mentions = await island.openPicker("@");
  await mentions.getByRole("option").filter({ hasText: "Trust Review" }).click();
  // Each piece of scope is shown before sending, and can be dropped.
  await expect(island.button("lumilio.mention.remove", { label: organize })).toBeVisible();
  await expect(island.button("lumilio.mention.remove", { label: "Trust Review" })).toBeVisible();

  await island.send("Organize these safely");

  await expect.poll(() => chatRequest?.mode).toBe("organize");
  expect(chatRequest?.mentions).toEqual([{ type: "album", id: "42", label: "Trust Review" }]);

  const confirm = island.button("lumilio.chat.confirmation.confirm");
  await expect(confirm).toBeVisible();
  await confirm.click();
  await resumeStarted;
  // Until the receipt arrives the decision is submitted, the run is still
  // working, and nothing claims success.
  await expect(confirm).toHaveCount(0);
  await expect(island.button("lumilio.input.stop")).toBeVisible();
  await expect(page.getByText("Added 2 photos to Trust Review.", { exact: true })).toHaveCount(0);

  releaseResume?.();
  const panel = await island.openInPanel();
  await expect(
    statusRegion(panel).getByText("Added 2 photos to Trust Review.", { exact: true }),
  ).toBeVisible();
  // The panel keeps the exact scope that turn was sent with.
  const scope = panel.root.getByRole("group", { name: t("lumilio.turnScope.label"), exact: true });
  await expect(scope.getByText(organize, { exact: true })).toBeVisible();
  await expect(scope.getByText("Trust Review", { exact: true })).toBeVisible();
});
