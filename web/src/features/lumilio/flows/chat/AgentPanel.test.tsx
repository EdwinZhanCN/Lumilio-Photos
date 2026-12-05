import { afterEach, beforeEach, describe, expect, it } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { seedSession } from "@test/session";
import { t } from "@test/i18n";
import { useDockStore } from "@/lib/agent";
import { PANEL_DEFAULT_WIDTH, usePanelStore } from "../../state/panelStore";
import { AgentPanel } from "./ChatDock";

const capabilities = (availability: "ready" | "disabled" | "not_configured") => ({
  ml: { tasks: {} },
  llm: {
    availability,
    agent_enabled: availability !== "disabled",
    configured: availability === "ready",
    provider: "test",
    model_name: "test-model",
  },
});

function serve(availability: "ready" | "disabled" | "not_configured", requests?: string[]) {
  worker.use(
    http.get("*/api/v1/capabilities", () => {
      requests?.push("capabilities");
      return HttpResponse.json(capabilities(availability));
    }),
    http.get("*/api/v1/agent/pins", () => HttpResponse.json([])),
    http.get("*/api/v1/people", () => HttpResponse.json({ people: [], total: 0 })),
    http.get("*/api/v1/albums", () => HttpResponse.json({ albums: [], total: 0 })),
    http.get("*/api/v1/assets/filter-options", () => HttpResponse.json({})),
  );
}

const open = () => useDockStore.setState({ collapsedOverride: false });

describe("AgentPanel", () => {
  beforeEach(async () => {
    await page.viewport(1280, 800);
    seedSession({ user_id: 1, username: "admin", role: "admin" });
  });
  afterEach(() => {
    useDockStore.setState({ collapsedOverride: null });
    usePanelStore.setState({ width: PANEL_DEFAULT_WIDTH, maximised: false });
  });

  it("mounts nothing and asks the Server for nothing while closed", async () => {
    const requests: string[] = [];
    serve("ready", requests);
    await renderWithProviders(<AgentPanel />, { auth: true });

    expect(document.getElementById("lumilio-chat-dock-panel")).toBeNull();
    await new Promise((resolve) => setTimeout(resolve, 150));
    expect(requests).toEqual([]);
  });

  it("says once, with a link to Settings, that the agent is turned off", async () => {
    serve("disabled");
    open();
    await renderWithProviders(<AgentPanel />, { auth: true });

    await expect.element(page.getByText(t("lumilio.agent.disabled"))).toBeVisible();
    await expect
      .element(page.getByRole("link", { name: t("lumilio.chat.openAiSettings") }))
      .toHaveAttribute("href", "/settings/ai");
    expect(page.getByRole("tab").elements()).toHaveLength(0);
    expect(page.getByRole("textbox").elements()).toHaveLength(0);
  });

  it("shows the conversation surface and composer with the state as a word, without tabs", async () => {
    serve("ready");
    open();
    await renderWithProviders(<AgentPanel />, { auth: true });

    await expect.element(page.getByText(t("lumilio.dock.title"), { exact: true })).toBeVisible();
    await expect.element(page.getByText(t("lumilio.dock.ready"), { exact: true })).toBeVisible();
    await expect.element(page.getByText(t("lumilio.chat.empty"))).toBeVisible();
    expect(page.getByRole("tab").elements()).toHaveLength(0);
    await expect
      .element(page.getByRole("textbox", { name: t("lumilio.input.label") }))
      .toBeVisible();
  });

  it("maximises, restores, and closes", async () => {
    serve("ready");
    open();
    await renderWithProviders(<AgentPanel />, { auth: true });

    await page.getByRole("button", { name: t("lumilio.panel.maximise") }).click();
    expect(usePanelStore.getState().maximised).toBe(true);
    await expect
      .element(page.getByRole("button", { name: t("lumilio.panel.restore") }))
      .toBeVisible();

    await page.getByRole("button", { name: t("lumilio.dock.close") }).click();
    expect(useDockStore.getState().collapsedOverride).toBe(true);
    expect(usePanelStore.getState().maximised).toBe(false);
  });

  it("resizes from its left edge with the arrow keys and remembers the width", async () => {
    serve("ready");
    open();
    await renderWithProviders(<AgentPanel />, { auth: true });

    const handle = page.getByRole("separator", { name: t("lumilio.panel.resize") });
    await expect.element(handle).toHaveAttribute("aria-valuenow", String(PANEL_DEFAULT_WIDTH));
    // Opening moves focus into the composer; then the handle takes it.
    await expect
      .element(page.getByRole("textbox", { name: t("lumilio.input.label") }))
      .toHaveFocus();
    (handle.element() as HTMLElement).focus();
    await userEvent.keyboard("{ArrowLeft}{ArrowLeft}");
    await expect.element(handle).toHaveAttribute("aria-valuenow", String(PANEL_DEFAULT_WIDTH + 32));
    expect(usePanelStore.getState().width).toBe(PANEL_DEFAULT_WIDTH + 32);
  });

  it("opens as a right-edge drawer without changing the main view width", async () => {
    serve("ready");
    await renderWithProviders(
      <div className="flex w-full">
        <main data-testid="main-view" className="min-w-0 flex-1">
          Main content
        </main>
        <AgentPanel />
      </div>,
      { auth: true },
    );

    const main = page.getByTestId("main-view").element() as HTMLElement;
    const widthBefore = main.getBoundingClientRect().width;

    open();
    const drawer = page.getByRole("complementary");
    await expect.element(drawer).toBeVisible();
    expect(getComputedStyle(drawer.element() as HTMLElement).position).toBe("fixed");
    expect(main.getBoundingClientRect().width).toBe(widthBefore);
  });

  it("closes on Escape", async () => {
    serve("ready");
    open();
    await renderWithProviders(<AgentPanel />, { auth: true });

    await expect
      .element(page.getByRole("textbox", { name: t("lumilio.input.label") }))
      .toBeVisible();
    await userEvent.keyboard("{Escape}");
    expect(useDockStore.getState().collapsedOverride).toBe(true);
  });

  it("is a full-screen dialog below 1024 px, with nothing to resize or maximise", async () => {
    await page.viewport(390, 800);
    serve("ready");
    open();
    await renderWithProviders(<AgentPanel />, { auth: true });

    const dialog = page.getByRole("dialog");
    await expect.element(dialog).toBeVisible();
    expect(page.getByRole("separator").elements()).toHaveLength(0);
    expect(page.getByRole("button", { name: t("lumilio.panel.maximise") }).elements()).toHaveLength(
      0,
    );
    const box = (dialog.element() as HTMLElement).getBoundingClientRect();
    expect(box.width).toBe(window.innerWidth);
  });
});
