// A probe-stack check, not a frozen spec (PROBE_ML=1): an Agent run that
// finds an asset (the confirm-add-to-album scenario's filter_assets) shows its
// result as a widget card; Pin keeps it on the Pinboard, where it renames,
// changes view, and is removed after Undo was offered; before that, `@`
// mentions it in a chat. The Server keeps each.
// The fake model has no scenario that calls the Server's `show` tool, so the
// probe adds the one `widget_show` side event that tool sends (its exact
// shape, tools/show.go) for the ref filter_assets really made. Everything
// after it (refs, pins, assets) is the real Server's.
import { expect, test } from "../fixtures/test";
import { agentPost, AgentIsland } from "../pages/agent.page";
import { LoginPage } from "../pages/login.page";
import { agentScenarioPrompt, prepareAgentAlbumFixture } from "../support/agentRuntime";
import { api } from "../support/api";
import { provisionWorkspace } from "../support/workspace";

type Pin = { pin_id: string; title: string; widget: string };

test("a found asset set pins to the Pinboard, renames, changes view and is removed", async ({ page }) => {
  test.setTimeout(150_000);
  const workspace = await provisionWorkspace(Date.now() % 100000 * 10 + 7);
  const fixture = await prepareAgentAlbumFixture(workspace, `${Date.now()}`);
  await new LoginPage(page).signIn(workspace.username, workspace.password);
  await page.route("**/api/v1/agent/chat", async (route) => {
    const response = await route.fetch();
    const body = await response.text();
    const refId = /"refId":"([^"]+)"/.exec(body)?.[1];
    if (!refId) return route.fulfill({ response, body });
    const show = `event: side_event\ndata: ${JSON.stringify({ type: "widget_show", timestamp: Date.now(), tool: { name: "show" }, data: { refId, count: 1, widget: "mosaic_card", params: { title: "Found" } } })}\n\n`;
    const cut = body.indexOf("\n\n") + 2;
    await route.fulfill({ response, body: body.slice(0, cut) + show + body.slice(cut) });
  });
  const island = new AgentIsland(page);
  await island.activate();
  const chat = agentPost(page, "/api/v1/agent/chat");
  await island.send(agentScenarioPrompt({ name: "confirm-add-to-album", filename: fixture.filename, album_title: fixture.albumTitle }));
  expect((await chat).status()).toBe(200);
  // The run pauses for approval first; approved, it continues in the panel.
  const confirm = island.button("lumilio.chat.confirmation.confirm");
  await expect(confirm).toBeVisible();
  const resumed = agentPost(page, "/api/v1/agent/chat/resume");
  await confirm.click();
  expect((await resumed).status()).toBe(200);
  const panel = await island.openInPanel();
  const pin = panel.root.getByRole("button", { name: "Pin", exact: true });
  await expect(pin).toBeVisible({ timeout: 30_000 });
  await pin.click();
  await expect(panel.root.getByText("Pinned", { exact: true })).toBeVisible();
  let pins: Pin[] = [];
  await expect.poll(async () => (pins = await api<Pin[]>("/api/v1/agent/pins", { token: workspace.token })).length).toBe(1);

  // `@` offers the pin among the mention kinds; picked, it rides the next chat.
  const field = panel.root.getByRole("textbox", { name: "Message to Lumilio Agent" });
  await field.fill("@Found");
  await panel.root.getByRole("option", { name: "Found", exact: true }).click();
  await expect(panel.root.getByRole("button", { name: "Remove Found", exact: true })).toBeVisible();
  const mentioned = agentPost(page, "/api/v1/agent/chat");
  await field.fill(agentScenarioPrompt({ name: "plain" }));
  await field.press("Enter");
  const sent = JSON.parse((await mentioned).request().postData() ?? "{}") as { mentions?: { type: string; id: string }[] };
  expect(sent.mentions).toEqual([{ type: "pin", id: pins[0]!.pin_id, label: "Found" }]);

  await page.goto("/collections/pinboard");
  const board = page.getByRole("list", { name: "Pinboard" });
  await expect(board.getByRole("listitem")).toHaveCount(1);
  const card = board.getByRole("listitem").first();
  await card.getByRole("combobox", { name: "View" }).click();
  await page.getByRole("option", { name: "Stat", exact: true }).click();
  await expect.poll(async () => (await api<Pin[]>("/api/v1/agent/pins", { token: workspace.token }))[0]?.widget).toBe("number_card");
  await expect(card.getByText("Assets", { exact: true })).toBeVisible();
  await card.getByRole("textbox", { name: "Rename", exact: true }).fill("Found photo");
  await card.getByRole("textbox", { name: "Rename", exact: true }).press("Enter");
  await expect.poll(async () => (await api<Pin[]>("/api/v1/agent/pins", { token: workspace.token }))[0]?.title).toBe("Found photo");

  await card.getByRole("button", { name: "Remove", exact: true }).click();
  await expect(page.getByText("Found photo will be removed in 5 seconds.", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Undo", exact: true }).click();
  await expect(board.getByRole("listitem")).toHaveCount(1);
  await board.getByRole("listitem").first().getByRole("button", { name: "Remove", exact: true }).click();
  await expect.poll(async () => (await api<Pin[]>("/api/v1/agent/pins", { token: workspace.token })).length, { timeout: 15_000 }).toBe(0);
  await expect(page.getByText("Nothing is pinned", { exact: true })).toBeVisible();
});
