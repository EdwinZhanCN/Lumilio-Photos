import { useLocation } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it } from "vite-plus/test";
import { userEvent } from "vitest/browser";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { resetLumilioSession } from "@/features/lumilio";
import TopSearch from "./TopSearch";

function serve(availability: "ready" | "disabled") {
  worker.use(
    http.get("*/api/v1/capabilities", () =>
      HttpResponse.json({
        ml: { tasks: {} },
        llm: {
          availability,
          agent_enabled: availability === "ready",
          configured: availability === "ready",
        },
      }),
    ),
    http.get("*/api/v1/agent/pins", () => HttpResponse.json([])),
    http.get("*/api/v1/people", () => HttpResponse.json({ people: [], total: 0 })),
    http.get("*/api/v1/albums", () => HttpResponse.json({ albums: [], total: 0 })),
    http.get("*/api/v1/assets/filter-options", () => HttpResponse.json({})),
  );
}

const sse = (events: [string, unknown][]) =>
  new HttpResponse(
    events.map(([event, data]) => `event: ${event}\ndata: ${JSON.stringify(data)}\n\n`).join(""),
    { headers: { "content-type": "text/event-stream" } },
  );

function Where() {
  const { pathname, search } = useLocation();
  return <output data-testid="where">{pathname + search}</output>;
}

describe("TopSearch", () => {
  beforeEach(() => serve("ready"));
  afterEach(() => resetLumilioSession());

  it("opens Assets with the query in the URL", async () => {
    const screen = await renderWithProviders(
      <>
        <TopSearch narrow={false} />
        <Where />
      </>,
      { route: "/collections/albums" },
    );

    await screen.getByRole("searchbox", { name: t("shell.search.assets") }).fill("red door");
    await userEvent.keyboard("{Enter}");
    await expect.element(screen.getByTestId("where")).toHaveTextContent("/?q=red+door");
  });

  it("searches music while inside Music", async () => {
    const screen = await renderWithProviders(
      <>
        <TopSearch narrow={false} />
        <Where />
      </>,
      { route: "/music?view=albums" },
    );

    await screen.getByRole("searchbox", { name: t("shell.search.music") }).fill("jazz");
    await userEvent.keyboard("{Enter}");
    await expect
      .element(screen.getByTestId("where"))
      .toHaveTextContent("/music?view=albums&q=jazz");
  });

  it("focuses the field on Ctrl+K", async () => {
    const screen = await renderWithProviders(<TopSearch narrow={false} />);

    await userEvent.keyboard("{Control>}k{/Control}");
    await expect
      .element(screen.getByRole("searchbox", { name: t("shell.search.assets") }))
      .toHaveFocus();
  });

  it("collapses to a button below 1024 px and expands on press", async () => {
    const screen = await renderWithProviders(<TopSearch narrow />);

    expect(screen.getByRole("searchbox").elements()).toEqual([]);
    await screen.getByRole("button", { name: t("shell.search.assets") }).click();
    await expect.element(screen.getByRole("searchbox")).toHaveFocus();
  });

  it("turns into the assistant's prompt and runs a turn on the shared conversation", async () => {
    let body: unknown;
    worker.use(
      http.post("*/api/v1/agent/chat", async ({ request }) => {
        body = await request.json();
        return sse([
          ["session_info", { thread_id: "thread-1", run_id: "run-1" }],
          [
            "side_event",
            {
              type: "tool_execution",
              timestamp: 1,
              tool: { name: "find_assets", executionId: "x1" },
              execution: { status: "success", message: "Found 3 assets" },
              data: { refId: "ref-1", count: 3 },
            },
          ],
          ["message", { output: "Three red doors." }],
          ["done", {}],
        ]);
      }),
    );
    const screen = await renderWithProviders(<TopSearch narrow={false} />);

    await screen.getByRole("button", { name: t("lumilio.island.activate") }).click();
    await screen.getByRole("combobox", { name: t("lumilio.input.prompt") }).fill("red doors");
    await userEvent.keyboard("{Enter}");

    await expect.poll(() => body).toMatchObject({ query: "red doors", mode: "free" });
    await expect.element(screen.getByText(t("lumilio.island.done"), { exact: true })).toBeVisible();
    await screen.getByRole("button", { name: t("lumilio.island.expand") }).click();
    await expect.element(screen.getByText("Three red doors.")).toBeVisible();
  });

  it("stays a search field when the assistant is off", async () => {
    serve("disabled");
    const screen = await renderWithProviders(<TopSearch narrow={false} />);

    await expect
      .element(screen.getByRole("searchbox", { name: t("shell.search.assets") }))
      .toBeVisible();
    expect(screen.getByRole("button", { name: t("lumilio.island.activate") }).elements()).toEqual(
      [],
    );
  });
});
