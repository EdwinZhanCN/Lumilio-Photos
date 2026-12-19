// An Agent run that finds an asset (the confirm-add-to-album scenario's
// filter_assets) shows its result as a widget card; Pin keeps it on the
// Pinboard, where it renames, changes view, and is removed after Undo was
// offered; before that, `@` mentions it in a chat. The Server keeps each.
// The Agent model fixture has no scenario that calls the Server's `show`
// tool, so the test adds the one `widget_show` side event that tool sends
// for the ref filter_assets really made. Everything after it (refs, pins,
// assets) is the real Server's.
import { expect, test } from "../fixtures/test";
import { agentPost, AgentIsland } from "../pages/agent.page";
import { LoginPage } from "../pages/login.page";
import { agentScenarioPrompt, prepareAgentAlbumFixture } from "../support/agentRuntime";
import { api } from "../support/api";
import { t } from "../support/i18n";

type Pin = { pin_id: string; title: string; widget: string };

test("@agent-runtime a found asset set pins to the Pinboard, renames, changes view and is removed", async ({ page, workspace }) => {
  test.fail(true, "client bug: in the Agent panel the @ mention picker's option list is covered by the transcript, so its option cannot be clicked");
  test.setTimeout(150_000);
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
  const pin = panel.root.getByRole("button", { name: t("lumilio.widgets.pin"), exact: true });
  await expect(pin).toBeVisible({ timeout: 30_000 });
  await pin.click();
  await expect(panel.root.getByText(t("lumilio.widgets.pinned"), { exact: true })).toBeVisible();
  let pins: Pin[] = [];
  await expect.poll(async () => (pins = await api<Pin[]>("/api/v1/agent/pins", { token: workspace.token })).length).toBe(1);

  // `@` offers the pin among the mention kinds; picked, it rides the next chat.
  const field = panel.root.getByRole("textbox", { name: t("lumilio.input.label") });
  await field.fill("@Found");
  // A bounded click: a covered option fails the step instead of the test's
  // time budget.
  await panel.root.getByRole("option", { name: "Found", exact: true }).click({ timeout: 15_000 });
  await expect(panel.root.getByRole("button", { name: t("lumilio.mention.remove", { label: "Found" }), exact: true })).toBeVisible();
  const mentioned = agentPost(page, "/api/v1/agent/chat");
  await field.fill(agentScenarioPrompt({ name: "plain" }));
  await field.press("Enter");
  const sent = JSON.parse((await mentioned).request().postData() ?? "{}") as { mentions?: { type: string; id: string }[] };
  expect(sent.mentions).toEqual([{ type: "pin", id: pins[0]!.pin_id, label: "Found" }]);

  await page.goto("/collections/pinboard");
  const board = page.getByRole("list", { name: t("shell.nav.pinboard") });
  await expect(board.getByRole("listitem")).toHaveCount(1);
  const card = board.getByRole("listitem").first();
  await card.getByRole("combobox", { name: t("lumilio.widgets.view.switcher") }).click();
  await page.getByRole("option", { name: t("lumilio.widgets.view.number"), exact: true }).click();
  await expect.poll(async () => (await api<Pin[]>("/api/v1/agent/pins", { token: workspace.token }))[0]?.widget).toBe("number_card");
  await expect(card.getByText(t("lumilio.widgets.fact.assets"), { exact: true })).toBeVisible();
  // A card's More menu renames it (a field in its title's place) and removes it.
  const cardMenu = async (card: typeof board, key: string) => {
    await card.getByRole("button", { name: t("lumilio.widgets.menu.more"), exact: true }).click();
    await page.getByRole("menuitem", { name: t(key), exact: true }).click();
  };
  await cardMenu(card, "lumilio.widgets.menu.rename");
  await card.getByRole("textbox", { name: t("lumilio.widgets.menu.rename"), exact: true }).fill("Found photo");
  await card.getByRole("textbox", { name: t("lumilio.widgets.menu.rename"), exact: true }).press("Enter");
  await expect.poll(async () => (await api<Pin[]>("/api/v1/agent/pins", { token: workspace.token }))[0]?.title).toBe("Found photo");

  await cardMenu(card, "lumilio.widgets.menu.remove");
  await expect(page.getByText(t("lumilio.pins.removePending", { title: "Found photo" }), { exact: true })).toBeVisible();
  await page.getByRole("button", { name: t("common.undo"), exact: true }).click();
  await expect(board.getByRole("listitem")).toHaveCount(1);
  await cardMenu(board.getByRole("listitem").first(), "lumilio.widgets.menu.remove");
  await expect.poll(async () => (await api<Pin[]>("/api/v1/agent/pins", { token: workspace.token })).length, { timeout: 15_000 }).toBe(0);
  await expect(page.getByText(t("lumilio.pins.emptyTitle"), { exact: true })).toBeVisible();
});
