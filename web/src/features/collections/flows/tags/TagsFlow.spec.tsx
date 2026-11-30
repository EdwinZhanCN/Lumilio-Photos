import "@/styles/App.css";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import Tags from "./TagsFlow";

function renderTags() {
  worker.use(http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })));
  return renderWithProviders(
    <MemoryRouter initialEntries={["/collections/tags"]}>
      <Routes>
        <Route path="/collections/tags" element={<Tags />} />
      </Routes>
    </MemoryRouter>,
    { router: false },
  );
}

const tags = [
  { tag_id: 1, tag_name: "sunset", source: "user", asset_count: 5 },
  { tag_id: 2, tag_name: "beach", source: "zeroshot", asset_count: 30 },
  { tag_id: 3, tag_name: "forest", source: "user", asset_count: 0 },
];

function firstTagLink(screen: Awaited<ReturnType<typeof renderTags>>) {
  return screen.getByRole("row").nth(1).getByRole("link");
}

describe("Tags index", () => {
  it("lists tags most used first and sorts by name from the header", async () => {
    worker.use(http.get("*/api/v1/assets/tag-summaries", () => HttpResponse.json({ tags })));

    const screen = await renderTags();

    await expect.element(firstTagLink(screen)).toHaveTextContent("beach");
    await screen.getByRole("button", { name: t("collections.tags.nameColumn") }).click();
    await expect.element(firstTagLink(screen)).toHaveTextContent("beach");
    await screen.getByRole("button", { name: t("collections.tags.nameColumn") }).click();
    await expect.element(firstTagLink(screen)).toHaveTextContent("sunset");
  });

  it("offers a way back when a search matches nothing", async () => {
    worker.use(
      http.get("*/api/v1/assets/tag-summaries", ({ request }) =>
        HttpResponse.json({
          tags: new URL(request.url).searchParams.get("q") ? [] : tags,
        }),
      ),
    );

    const screen = await renderTags();
    await expect.element(screen.getByRole("link", { name: "beach" })).toBeVisible();
    await screen.getByRole("textbox", { name: t("collections.tags.searchLabel") }).fill("zzz");

    await expect.element(screen.getByText(t("collections.tags.filteredEmptyTitle"))).toBeVisible();
    await screen.getByRole("button", { name: t("collectionState.filteredEmpty.clear") }).click();
    await expect.element(screen.getByRole("link", { name: "beach" })).toBeVisible();
  });

  it("says so when there are no tags and when loading fails", async () => {
    worker.use(http.get("*/api/v1/assets/tag-summaries", () => HttpResponse.json({ tags: [] })));
    const empty = await renderTags();
    await expect.element(empty.getByText(t("collections.tags.emptyTitle"))).toBeVisible();
    await empty.unmount();

    worker.use(
      http.get("*/api/v1/assets/tag-summaries", () =>
        HttpResponse.json({ title: "Failed" }, { status: 500 }),
      ),
    );
    const failed = await renderTags();
    await expect.element(failed.getByText(t("collections.tags.loadError"))).toBeVisible();
  });
});
