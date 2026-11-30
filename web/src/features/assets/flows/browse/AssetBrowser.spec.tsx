import "@/styles/App.css";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { page } from "vite-plus/test/browser";
import { beforeEach, describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { WorkerProvider } from "@/contexts/WorkerProvider";
import { AssetBrowser } from "./AssetBrowser";
import { AssetBrowserScope } from "./selection/AssetBrowserScope";

const item = (id: string, extra: Record<string, unknown> = {}) => ({
  type: "media_item",
  id: `media:${id}`,
  media_item: {
    media_item_id: id,
    media_kind: "photo",
    primary_asset: {
      asset_id: id,
      type: "PHOTO",
      original_filename: `${id}.jpg`,
      width: 300,
      height: 200,
      taken_time: "2025-03-10T12:00:00Z",
      capture_offset_minutes: 0,
      ...extra,
    },
  },
});

function serve({
  list = ["a", "b", "c"],
  search,
  status = 200,
}: {
  list?: string[];
  search?: { top: string[]; results: string[]; enabled?: boolean };
  status?: number;
} = {}) {
  const searches: unknown[] = [];
  worker.use(
    http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })),
    http.get("*/api/v1/assets/:id/thumbnail", () => new HttpResponse(null, { status: 204 })),
    http.post("*/api/v1/assets/list", () =>
      status === 200
        ? HttpResponse.json({
            items: list.map((id) => item(id)),
            total_visible: list.length,
            limit: 50,
            offset: 0,
          })
        : HttpResponse.json({ type: "about:blank", status }, { status }),
    ),
    http.post("*/api/v1/assets/search", async ({ request }) => {
      searches.push(await request.json());
      return HttpResponse.json({
        top_items: (search?.top ?? []).map((id) => item(id)),
        result_items: (search?.results ?? []).map((id) => item(id)),
        results_total_visible: search?.results.length ?? 0,
        top_results_meta: { enabled: search?.enabled ?? true, degraded: false },
      });
    }),
  );
  return searches;
}

function Where() {
  const { pathname, search } = useLocation();
  return <output data-testid="where">{pathname + search}</output>;
}

function renderBrowser(route = "/assets") {
  return renderWithProviders(
    <MemoryRouter initialEntries={[route]}>
      <Where />
      <Routes>
        <Route
          path="/assets/*"
          element={
            <div style={{ height: 720, width: 1400, display: "flex", flexDirection: "column" }}>
              <AssetBrowserScope scopeId="browser-spec">
                <WorkerProvider>
                  <AssetBrowser />
                </WorkerProvider>
              </AssetBrowserScope>
            </div>
          }
        />
      </Routes>
    </MemoryRouter>,
    { router: false },
  );
}

describe("Assets page", () => {
  beforeEach(async () => {
    await page.viewport(1600, 900);
  });

  it("is one header row: title and count, the type switch, then the quiet controls", async () => {
    serve({ list: ["a", "b", "c"] });
    const screen = await renderBrowser();

    await expect
      .element(screen.getByRole("heading", { name: t("assets.all.title") }))
      .toBeVisible();
    await expect.element(screen.getByText("3", { exact: true }).first()).toBeVisible();
    for (const key of [
      "assets.filterTool.common.all",
      "assets.typeSwitch.photos",
      "assets.typeSwitch.videos",
      "assets.typeSwitch.audio",
    ]) {
      await expect.element(screen.getByRole("radio", { name: t(key) })).toBeVisible();
    }
    await expect
      .element(
        screen.getByRole("button", { name: t("assets.filterTool.main.filters_button_title") }),
      )
      .toBeVisible();
    await expect
      .element(
        screen.getByRole("button", { name: t("assets.assetsPageHeader.selectionMode.label") }),
      )
      .toBeVisible();
    // Scanning moved to Storage and search moved to the top bar.
    await expect
      .element(screen.getByRole("button", { name: t("assets.assetsPageHeader.scan.label") }))
      .not.toBeInTheDocument();
    await expect
      .element(screen.getByRole("button", { name: t("assets.searchAriaLabel") }))
      .not.toBeInTheDocument();
  });

  it("writes the type switch to the URL", async () => {
    serve();
    const screen = await renderBrowser();

    await screen.getByRole("radio", { name: t("assets.typeSwitch.videos") }).click();
    await expect
      .poll(() => screen.getByTestId("where").element().textContent)
      .toMatch(/type=video/);
    await screen.getByRole("radio", { name: t("assets.filterTool.common.all") }).click();
    await expect.poll(() => screen.getByTestId("where").element().textContent).not.toMatch(/type=/);
  });

  it("replaces the header with the selection bar while selecting", async () => {
    serve();
    const screen = await renderBrowser();

    await screen
      .getByRole("button", { name: t("assets.assetsPageHeader.selectionMode.label") })
      .click();
    await screen.getByRole("button", { name: /a\.jpg/ }).click();

    await expect.element(screen.getByText(t("selection.count", { count: 1 }))).toBeVisible();
    await expect
      .element(screen.getByRole("heading", { name: t("assets.all.title") }))
      .not.toBeInTheDocument();
    await expect
      .element(screen.getByRole("button", { name: /a\.jpg/ }))
      .toHaveAttribute("aria-pressed", "true");
  });

  it("says an empty library in one sentence", async () => {
    serve({ list: [] });
    const screen = await renderBrowser();

    await expect.element(screen.getByText(t("assets.all.emptyTitle"))).toBeVisible();
    await expect.element(screen.getByText(t("assets.all.emptyDescription"))).toBeVisible();
  });

  it("fails inside the page with a retry path", async () => {
    serve({ status: 500 });
    const screen = await renderBrowser();

    await expect.element(screen.getByRole("alert")).toBeVisible();
    await expect.element(screen.getByRole("button", { name: t("common.retry") })).toBeVisible();
  });

  it("shows the query itself as a removable chip and clears it", async () => {
    const searches = serve({ search: { top: [], results: ["a"] } });
    const screen = await renderBrowser("/assets?q=sunset");

    await expect.element(screen.getByText("sunset", { exact: true })).toBeVisible();
    await expect.poll(() => searches.length).toBeGreaterThan(0);
    await screen
      .getByRole("button", {
        name: t("assets.assetsPageHeader.activeFilters.removeQuery", { query: "sunset" }),
      })
      .click();
    await expect.poll(() => screen.getByTestId("where").element().textContent).not.toMatch(/q=/);
  });

  it("offers to clear a search that found nothing", async () => {
    serve({ search: { top: [], results: [] } });
    const screen = await renderBrowser("/assets?q=nothing");

    await expect.element(screen.getByText(t("assets.all.emptySearchTitle"))).toBeVisible();
    await screen
      .getByRole("button", { name: t("collectionState.filteredEmpty.clear"), exact: true })
      .first()
      .click();
    await expect.poll(() => screen.getByTestId("where").element().textContent).not.toMatch(/q=/);
  });

  it("draws the best matches as a taller first row when the Server marks the cut", async () => {
    serve({
      search: {
        top: ["t1", "t2", "t3"],
        results: ["r1", "r2", "r3", "r4", "r5", "r6"],
        enabled: true,
      },
    });
    const screen = await renderBrowser("/assets?q=sunset");

    await expect.element(screen.getByRole("button", { name: /t1\.jpg/ })).toBeVisible();
    const height = (id: string) =>
      (document.querySelector(`[data-asset-id="${id}"]`) as HTMLElement).getBoundingClientRect()
        .height;
    await expect.poll(() => height("r1")).toBeGreaterThan(100);
    const ratio = height("t1") / height("r1");
    expect(ratio).toBeGreaterThan(1.2);
    expect(ratio).toBeLessThan(1.8);
  });

  it("draws a plain wall when the Server does not mark a cut", async () => {
    serve({ search: { top: ["t1", "t2", "t3"], results: ["r1", "r2", "r3"], enabled: false } });
    const screen = await renderBrowser("/assets?q=sunset");

    await expect.element(screen.getByRole("button", { name: /t1\.jpg/ })).toBeVisible();
    const height = (id: string) =>
      (document.querySelector(`[data-asset-id="${id}"]`) as HTMLElement).getBoundingClientRect()
        .height;
    // Without a marked cut the matches share the wall's own row height.
    await expect.poll(() => height("t1")).toBeLessThan(height("r1") * 1.2);
  });
});
