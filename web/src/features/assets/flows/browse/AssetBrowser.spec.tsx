import "@/styles/App.css";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { page, userEvent } from "vite-plus/test/browser";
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
  imageSearch = false,
}: {
  list?: string[];
  search?: { top: string[]; results: string[]; enabled?: boolean };
  status?: number;
  /** Image Semantic Analysis is on and reachable: a picture can be the query. */
  imageSearch?: boolean;
} = {}) {
  const searches: unknown[] = [];
  const lists: unknown[] = [];
  worker.use(
    http.get("*/api/v1/capabilities", () =>
      HttpResponse.json({
        ml: {
          discovery_state: "healthy",
          tasks: {
            semantic_image_embed: { enabled: imageSearch, available: imageSearch },
            semantic_text_embed: { enabled: imageSearch, available: imageSearch },
          },
        },
        llm: { availability: "disabled", agent_enabled: false, configured: false },
      }),
    ),
    http.post("*/api/v1/assets/search/by-image", async ({ request }) => {
      const form = await request.formData();
      searches.push({ byImage: (form.get("file") as File | null)?.name });
      return HttpResponse.json({
        top_items: [],
        result_items: (search?.results ?? []).map((id) => item(id)),
        results_total_visible: search?.results.length ?? 0,
        top_results_meta: { enabled: true, degraded: false },
      });
    }),
    http.get("*/api/v1/assets/:id/availability", () => HttpResponse.json({ message: "available" })),
    http.get("*/api/v1/assets/:id/media-item", ({ params }) =>
      HttpResponse.json({
        asset_id: params.id,
        media_item: { media_kind: "photo", primary_asset_id: params.id, components: [] },
      }),
    ),
    http.get("*/api/v1/assets/:id/tags", () => HttpResponse.json({ tags: [] })),
    http.get("*/api/v1/assets/:id", ({ params }) => HttpResponse.json({ asset_id: params.id })),
    http.get("*/api/v1/albums*", () => HttpResponse.json({ albums: [] })),
    http.get("*/api/v1/share-links", () => HttpResponse.json({ items: [] })),
    http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })),
    http.get("*/api/v1/assets/:id/thumbnail", () => new HttpResponse(null, { status: 204 })),
    http.post("*/api/v1/assets/list", async ({ request }) => {
      lists.push(await request.json());
      return status === 200
        ? HttpResponse.json({
            items: list.map((id) => item(id)),
            total_visible: list.length,
            limit: 50,
            offset: 0,
          })
        : HttpResponse.json({ type: "about:blank", status }, { status });
    }),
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
  return Object.assign(searches, { lists });
}

function Where() {
  const { pathname, search } = useLocation();
  return <output data-testid="where">{pathname + search}</output>;
}

const fileInput = () => document.querySelector<HTMLInputElement>('input[type="file"]');

function renderBrowser(route = "/assets") {
  return renderWithProviders(
    <MemoryRouter initialEntries={[route]}>
      <Where />
      <Routes>
        <Route
          path="/assets/:assetId?"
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
    ]) {
      await expect.element(screen.getByRole("radio", { name: t(key) })).toBeVisible();
    }
    await expect
      .element(screen.getByRole("radio", { name: t("assets.typeSwitch.audio") }))
      .not.toBeInTheDocument();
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
  });

  it("writes the type switch to the URL", async () => {
    const reqs = serve();
    const screen = await renderBrowser();

    await expect.poll(() => reqs.lists.length).toBeGreaterThan(0);
    expect((reqs.lists[0] as { filter?: { types?: string[] } }).filter?.types).toEqual([
      "PHOTO",
      "VIDEO",
    ]);

    await screen.getByRole("radio", { name: t("assets.typeSwitch.videos") }).click();
    await expect
      .poll(() => screen.getByTestId("where").element().textContent)
      .toMatch(/type=video/);
    await screen.getByRole("radio", { name: t("assets.filterTool.common.all") }).click();
    await expect.poll(() => screen.getByTestId("where").element().textContent).not.toMatch(/type=/);
  });

  it("filters Audio through the Filter panel and surfaces it as a removable chip", async () => {
    const reqs = serve();
    const screen = await renderBrowser();

    await screen
      .getByRole("button", { name: t("assets.filterTool.main.filters_button_title") })
      .click();
    await screen.getByRole("combobox", { name: t("assets.filterTool.typeSection.title") }).click();
    await screen.getByRole("option", { name: t("assets.typeSwitch.audio") }).click();
    await screen.getByRole("button", { name: t("assets.filterTool.main.apply_button") }).click();

    await expect
      .poll(() => screen.getByTestId("where").element().textContent)
      .toMatch(/type=audio/);
    await expect
      .poll(() =>
        reqs.lists.some(
          (entry) => (entry as { filter?: { type?: string } }).filter?.type === "AUDIO",
        ),
      )
      .toBe(true);

    const removeAudioChip = screen.getByRole("button", {
      name: t("assets.assetsPageHeader.activeFilters.removeNamed", {
        label: t("assets.typeSwitch.audio"),
      }),
    });
    await expect.element(removeAudioChip).toBeVisible();
    await removeAudioChip.click();
    await expect.poll(() => screen.getByTestId("where").element().textContent).not.toMatch(/type=/);
  });

  it("includes audio by default when includeAudio is enabled", async () => {
    const reqs = serve();
    await renderWithProviders(
      <MemoryRouter initialEntries={["/collections/trash"]}>
        <AssetBrowserScope scopeId="trash-spec">
          <WorkerProvider>
            <div style={{ height: 720, width: 1400, display: "flex", flexDirection: "column" }}>
              <AssetBrowser includeAudio />
            </div>
          </WorkerProvider>
        </AssetBrowserScope>
      </MemoryRouter>,
      { router: false },
    );

    await expect.poll(() => reqs.lists.length).toBeGreaterThan(0);
    expect((reqs.lists[0] as { filter?: { types?: string[] } }).filter?.types).toEqual([
      "PHOTO",
      "VIDEO",
      "AUDIO",
    ]);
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

  it("says an empty collection of assets in one sentence", async () => {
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

  it("says where the open asset stands in the whole collection", async () => {
    serve({ list: ["a", "b", "c"] });
    const screen = await renderBrowser("/assets/b");

    await expect
      .element(screen.getByText(t("assets.viewer.position", { index: 2, total: 3 })))
      .toBeVisible();
  });

  it("offers Search by image only while Image Semantic Analysis can read a picture", async () => {
    serve({ imageSearch: false });
    const screen = await renderBrowser();
    await expect
      .element(screen.getByRole("heading", { name: t("assets.all.title") }))
      .toBeVisible();

    await screen
      .getByRole("button", { name: t("assets.assetsPageHeader.sortByOptions.dateCaptured") })
      .click();
    await expect
      .element(screen.getByRole("menuitem", { name: t("assets.searchByImage.entry") }))
      .not.toBeInTheDocument();
    expect(fileInput()).toBeNull();
  });

  it("searches by a chosen picture and shows it as a removable chip named by the file", async () => {
    const searches = serve({ imageSearch: true, search: { top: [], results: ["a"] } });
    const screen = await renderBrowser();
    // The entry exists once the capabilities say a picture can be read.
    await expect.poll(fileInput).not.toBeNull();

    await screen
      .getByRole("button", { name: t("assets.assetsPageHeader.sortByOptions.dateCaptured") })
      .click();
    await expect
      .element(screen.getByRole("menuitem", { name: t("assets.searchByImage.entry") }))
      .toBeVisible();

    await screen.getByRole("menuitem", { name: t("assets.searchByImage.entry") }).click();
    await userEvent.upload(fileInput()!, new File(["x"], "query.jpg", { type: "image/jpeg" }));

    await expect.poll(() => searches).toContainEqual({ byImage: "query.jpg" });
    await expect
      .element(
        screen.getByText(
          t("assets.assetsPageHeader.activeFilters.similarTo", { name: "query.jpg" }),
        ),
      )
      .toBeVisible();

    await screen
      .getByRole("button", {
        name: t("assets.assetsPageHeader.activeFilters.removeSimilar", { name: "query.jpg" }),
      })
      .click();
    await expect
      .element(
        screen.getByText(
          t("assets.assetsPageHeader.activeFilters.similarTo", { name: "query.jpg" }),
        ),
      )
      .not.toBeInTheDocument();
  });

  it("draws no title of its own when the page around it already has one", async () => {
    serve();
    const screen = await renderWithProviders(
      <MemoryRouter initialEntries={["/assets"]}>
        <AssetBrowserScope scopeId="embedded-spec">
          <WorkerProvider>
            <div style={{ height: 720, width: 1400, display: "flex", flexDirection: "column" }}>
              <AssetBrowser embedded title="Holiday" />
            </div>
          </WorkerProvider>
        </AssetBrowserScope>
      </MemoryRouter>,
      { router: false },
    );

    await expect.element(screen.getByRole("button", { name: /a\.jpg/ })).toBeVisible();
    expect(screen.getByRole("heading").elements()).toHaveLength(0);
  });
});
