import "@/styles/App.css";
import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { WorkerProvider } from "@/contexts/WorkerProvider";
import { StudioEditMvp } from "./StudioWorkspaceFlow";

describe("Studio without an asset", () => {
  it("says what to do in one sentence and offers the asset picker as its one action", async () => {
    worker.use(
      http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })),
      http.post("*/api/v1/assets/list", () =>
        HttpResponse.json({ items: [], total_visible: 0, limit: 50, offset: 0 }),
      ),
    );
    const screen = await renderWithProviders(
      <WorkerProvider>
        <StudioEditMvp />
      </WorkerProvider>,
      { route: "/studio" },
    );

    await expect.element(screen.getByText(t("studio.empty.sentence"))).toBeVisible();
    // No landing page: no tool cards, no recent list, no editor chrome.
    await expect
      .element(screen.getByRole("button", { name: t("studio.editor.export"), exact: true }))
      .not.toBeInTheDocument();
    expect(screen.getByRole("button").elements()).toHaveLength(1);

    await screen.getByRole("button", { name: t("studio.empty.action"), exact: true }).click();
    await expect
      .element(screen.getByRole("dialog", { name: t("studio.pickPhoto") }))
      .toBeVisible();
  });
});
