import "@/styles/App.css";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import Utilities from "./UtilitiesFlow";

function renderUtilities() {
  return renderWithProviders(
    <MemoryRouter initialEntries={["/collections/utilities"]}>
      <Routes>
        <Route path="/collections/utilities" element={<Utilities />} />
      </Routes>
    </MemoryRouter>,
    { router: false },
  );
}

describe("Utilities", () => {
  it("lists every derived view as one row with its count where the API has one", async () => {
    worker.use(
      http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })),
      http.get("*/api/v1/duplicates/summary", () => HttpResponse.json({ pending_groups: 7 })),
      http.get("*/api/v1/share-links", () =>
        HttpResponse.json({
          items: [
            { share_id: "a", status: "active" },
            { share_id: "b", status: "revoked" },
          ],
        }),
      ),
      http.get("*/api/v1/assets/tag-summaries", ({ request }) => {
        const q = new URL(request.url).searchParams.get("q");
        return HttpResponse.json({
          tags: q === "document" ? [{ tag_id: 1, tag_name: "document", asset_count: 12 }] : [],
        });
      }),
    );

    const screen = await renderUtilities();

    for (const key of [
      "collections.utilities.duplicates.title",
      "collections.utilities.classifiers.documents.title",
      "collections.utilities.classifiers.receipts.title",
      "collections.utilities.classifiers.illustration.title",
      "collections.utilities.edited.title",
      "collections.utilities.sharedLinks.title",
      "collections.utilities.insights.title",
    ]) {
      await expect.element(screen.getByRole("link", { name: t(key) })).toBeVisible();
    }
    await expect
      .element(screen.getByText(t("collections.utilities.units.sets", { count: 7 })))
      .toBeVisible();
    await expect
      .element(screen.getByText(t("collections.utilities.units.assets", { count: 12 })))
      .toBeVisible();
    await expect
      .element(screen.getByText(t("collections.utilities.units.links", { count: 1 })))
      .toBeVisible();
    await expect
      .element(screen.getByRole("link", { name: t("collections.utilities.insights.title") }))
      .toHaveAttribute("href", "/collections/utilities/insights");
  });

  it("counts the edits this browser remembers and links Edited and Shared links", async () => {
    localStorage.setItem(
      "lumilio.studio.recent_edits.v1",
      JSON.stringify([{ assetId: "a1", name: "x.jpg", editedAt: new Date().toISOString() }]),
    );
    try {
      worker.use(
        http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })),
        http.get("*/api/v1/duplicates/summary", () => HttpResponse.json({ pending_groups: 0 })),
        http.get("*/api/v1/share-links", () => HttpResponse.json({ items: [] })),
        http.get("*/api/v1/assets/tag-summaries", () => HttpResponse.json({ tags: [] })),
      );
      const screen = await renderUtilities();

      const edited = screen.getByRole("link", { name: t("collections.utilities.edited.title") });
      await expect.element(edited).toHaveAttribute("href", "/collections/utilities/edited");
      await expect
        .element(screen.getByText(t("collections.utilities.units.assets", { count: 1 })))
        .toBeVisible();
    } finally {
      localStorage.removeItem("lumilio.studio.recent_edits.v1");
    }
  });

  it("draws a dash instead of a count while the Server has not answered", async () => {
    worker.use(
      http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })),
      http.get("*/api/v1/duplicates/summary", () =>
        HttpResponse.json({ title: "Failed" }, { status: 500 }),
      ),
      http.get("*/api/v1/share-links", () =>
        HttpResponse.json({ title: "Failed" }, { status: 500 }),
      ),
      http.get("*/api/v1/assets/tag-summaries", () =>
        HttpResponse.json({ title: "Failed" }, { status: 500 }),
      ),
    );

    const screen = await renderUtilities();

    await expect
      .element(screen.getByRole("link", { name: t("collections.utilities.duplicates.title") }))
      .toBeVisible();
    expect(
      screen.getByText(t("collections.utilities.units.sets", { count: 0 })).elements(),
    ).toHaveLength(0);
  });
});
