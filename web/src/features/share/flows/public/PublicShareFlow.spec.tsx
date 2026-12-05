import { MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import PublicShare from "./PublicShareFlow";

function renderAt(path: string) {
  return renderWithProviders(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/s/:token" element={<PublicShare />} />
        <Route path="/s/:token/:assetId" element={<PublicShare />} />
      </Routes>
    </MemoryRouter>,
    { router: false },
  );
}

describe("PublicShare", () => {
  it("says in one sentence that an unavailable link is unavailable", async () => {
    worker.use(
      http.get("*/api/v1/public/shares/dead", () => new HttpResponse(null, { status: 404 })),
    );
    const screen = await renderAt("/s/dead");
    await expect.element(screen.getByText(t("share.public.unavailable.title"))).toBeInTheDocument();
  });

  it("shows title, count, download, the grid, and opens the lightbox", async () => {
    worker.use(
      http.get("*/api/v1/public/shares/live", () =>
        HttpResponse.json({
          title: "Family",
          asset_count: 2,
          allow_download: true,
          include_originals: true,
        }),
      ),
      http.post("*/api/v1/public/shares/live/assets/list", () =>
        HttpResponse.json({
          total: 2,
          items: [
            { asset_id: "x1", type: "PHOTO", width: 300, height: 200 },
            { asset_id: "x2", type: "VIDEO", width: 300, height: 200, duration: 75 },
          ],
        }),
      ),
    );
    const screen = await renderAt("/s/live");

    await expect
      .element(screen.getByRole("heading", { level: 1, name: "Family" }))
      .toBeInTheDocument();
    await expect.element(screen.getByText("1:15")).toBeInTheDocument();
    await expect
      .element(screen.getByRole("button", { name: t("share.public.header.downloadAll") }))
      .toBeInTheDocument();

    await screen
      .getByRole("button", { name: t("share.public.grid.open", { position: 1 }) })
      .click();
    await expect
      .element(screen.getByRole("dialog", { name: t("share.public.lightbox.label") }))
      .toBeInTheDocument();
    await expect
      .element(screen.getByRole("button", { name: t("share.public.lightbox.download") }))
      .toBeInTheDocument();
  });
});
