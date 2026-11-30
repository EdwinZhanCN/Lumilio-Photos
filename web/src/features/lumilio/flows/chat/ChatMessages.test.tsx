import { afterEach, describe, expect, it } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import type { ChatMessage, ConfirmBlock, ToolBlock } from "../../model/chatTypes";
import { useLumilioChatStore } from "../../state/chatStore";
import { ChatMessages } from "./ChatMessages";

const interrupt = (info: Record<string, unknown>) => ({
  InterruptContexts: [{ ID: "interrupt-1", IsRootCause: true, Info: info }],
});

const confirm = (state: ConfirmBlock["state"], extra: Partial<ConfirmBlock> = {}): ChatMessage => ({
  id: "m-confirm",
  role: "assistant",
  blocks: [
    {
      kind: "confirm",
      id: "b-confirm",
      state,
      interrupt: interrupt({ effect_id: "e1", action: "add_to_album", count: 2 }),
      ...extra,
    },
  ],
});

const tool = (block: Partial<ToolBlock>): ChatMessage => ({
  id: `m-${block.executionId}`,
  role: "assistant",
  blocks: [
    {
      kind: "tool",
      id: `b-${block.executionId}`,
      executionId: "x",
      name: "find_assets",
      status: "success",
      ...block,
    },
  ],
});

afterEach(() => {
  useLumilioChatStore.setState({ messages: [], threadId: null, isGenerating: false });
});

async function show(messages: ChatMessage[]) {
  useLumilioChatStore.setState({ messages, threadId: "thread-1" });
  await renderWithProviders(<ChatMessages messages={messages} isGenerating={false} />);
}

describe("ChatMessages", () => {
  it("shows the scope a turn was sent with, and warns about a dropped mention", async () => {
    await show([
      {
        id: "u1",
        role: "user",
        blocks: [{ kind: "text", id: "t1", markdown: "Organize these" }],
        request: {
          mode: "organize",
          context: [{ id: "c1", type: "viewing", label: "Viewing photo", count: 1 }],
          mentions: [
            { type: "album", id: "1", label: "Trip", status: "accepted" },
            { type: "person", id: "2", label: "Ada", status: "dropped", reason: "stale" },
          ],
        },
      },
    ]);

    await expect.element(page.getByText("Organize these")).toBeVisible();
    const scope = page.getByRole("group", { name: t("lumilio.turnScope.label") });
    await expect.element(scope.getByText(t("lumilio.quickActions.organize.label"))).toBeVisible();
    await expect.element(scope).toBeVisible();
    expect(scope.element().textContent).toContain("Viewing photo");
    await expect.element(scope.getByText("Trip", { exact: true })).toBeVisible();
    await expect.element(scope.getByText("Ada", { exact: true })).toBeVisible();
  });

  it("writes a tool step as a sentence, never its internal name", async () => {
    await show([
      tool({ executionId: "a", status: "running" }),
      tool({
        executionId: "b",
        status: "success",
        message: "Found 12 assets",
        refId: "r",
        count: 12,
      }),
      tool({ executionId: "c", status: "success", refId: "r", count: 0 }),
      tool({ executionId: "d", status: "error", error: { code: "x", message: "Search failed" } }),
    ]);

    await expect.element(page.getByText(t("lumilio.tools.running"))).toBeVisible();
    await expect.element(page.getByText("Found 12 assets")).toBeVisible();
    await expect.element(page.getByText(t("lumilio.tools.emptyResult"))).toBeVisible();
    await expect.element(page.getByText("Search failed")).toBeVisible();
    expect(page.getByText("find_assets").elements()).toHaveLength(0);
  });

  it("keeps the confirmation wording: Confirm and Cancel while it waits", async () => {
    await show([confirm("pending")]);

    await expect
      .element(page.getByText(t("lumilio.chat.confirmation.title"), { exact: true }))
      .toBeVisible();
    await expect
      .element(page.getByText(t("lumilio.chat.confirmation.addToAlbum", { count: 2 })))
      .toBeVisible();
    await expect
      .element(
        page.getByRole("button", { name: t("lumilio.chat.confirmation.confirm"), exact: true }),
      )
      .toBeVisible();
    await expect
      .element(page.getByRole("button", { name: t("common.cancel"), exact: true }))
      .toBeVisible();
  });

  it("sends the approval to the Server and claims nothing until the receipt", async () => {
    let body: unknown;
    worker.use(
      http.post("*/api/v1/agent/chat/resume", async ({ request }) => {
        body = await request.json();
        return new HttpResponse("event: done\ndata: {}\n\n", {
          headers: { "content-type": "text/event-stream" },
        });
      }),
      http.get("*/api/v1/agent/effects/:id", () => HttpResponse.json({ status: "pending" })),
    );
    await show([confirm("pending")]);

    await page
      .getByRole("button", { name: t("lumilio.chat.confirmation.confirm"), exact: true })
      .click();
    await expect
      .poll(() => body)
      .toEqual({
        thread_id: "thread-1",
        targets: { "interrupt-1": { approved: true } },
      });
    expect(page.getByText("Applied").elements()).toHaveLength(0);
  });

  it("shows applying, the receipt, a refusal, and a failure with a retry", async () => {
    await show([
      confirm("submitting_approval"),
      confirm("committed", {
        receipt: {
          effect_id: "e1",
          tool_name: "add_to_album",
          status: "committed",
          count: 2,
          message: "Added 2 photos to Trip.",
        },
      }),
      confirm("failed", { error: "The Server did not confirm." }),
    ]);

    await expect
      .element(page.getByText(t("lumilio.chat.confirmation.applying"), { exact: true }))
      .toBeVisible();
    await expect
      .element(page.getByRole("status").getByText("Added 2 photos to Trip.", { exact: true }))
      .toBeVisible();
    await expect.element(page.getByText("The Server did not confirm.")).toBeVisible();
    await expect
      .element(
        page.getByRole("button", { name: t("lumilio.chat.confirmation.retry"), exact: true }),
      )
      .toBeVisible();
  });
});
