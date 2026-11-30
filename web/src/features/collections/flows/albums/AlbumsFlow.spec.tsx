import "@/styles/App.css";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import Albums from "./AlbumsFlow";

function serveCommon() {
  worker.use(
    http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })),
    http.get("*/api/v1/assets/:id/thumbnail", () => new HttpResponse(null, { status: 204 })),
  );
}

function renderAlbums() {
  return renderWithProviders(
    <MemoryRouter initialEntries={["/collections/albums"]}>
      <Routes>
        <Route path="/collections/albums" element={<Albums />} />
        <Route path="/collections/:albumId" element={<p>Album opened</p>} />
      </Routes>
    </MemoryRouter>,
    { router: false },
  );
}

describe("Albums index", () => {
  it("lays albums out as cover tiles that open the album", async () => {
    serveCommon();
    worker.use(
      http.get("*/api/v1/albums", () =>
        HttpResponse.json({
          total: 2,
          albums: [
            { album_id: 7, album_name: "Summer Trip", asset_count: 12, cover_asset_id: "a1" },
            { album_id: 8, album_name: "City Walks", asset_count: 0 },
          ],
        }),
      ),
    );

    const screen = await renderAlbums();

    await expect
      .element(screen.getByRole("heading", { name: t("collections.albums") }))
      .toBeVisible();
    const tile = screen.getByRole("link", { name: "Summer Trip" });
    await expect.element(tile).toHaveAttribute("href", "/collections/7");
    await expect.element(screen.getByRole("link", { name: "City Walks" })).toBeVisible();
    await expect
      .element(screen.getByRole("button", { name: t("collections.newAlbum") }))
      .toBeVisible();
  });

  it("says so, in a sentence, when there are no albums", async () => {
    serveCommon();
    worker.use(http.get("*/api/v1/albums", () => HttpResponse.json({ total: 0, albums: [] })));

    const screen = await renderAlbums();

    await expect.element(screen.getByText(t("collections.emptyAlbums"))).toBeVisible();
    await expect.element(screen.getByText(t("collections.emptyAlbumsSentence"))).toBeVisible();
  });

  it("shows the failure with a retry path that recovers", async () => {
    serveCommon();
    let calls = 0;
    worker.use(
      http.get("*/api/v1/albums", () => {
        calls += 1;
        if (calls === 1) return HttpResponse.json({ title: "Failed" }, { status: 500 });
        return HttpResponse.json({
          total: 1,
          albums: [{ album_id: 1, album_name: "Recovered", asset_count: 3 }],
        });
      }),
    );

    const screen = await renderAlbums();

    await expect.element(screen.getByText(t("collections.albumsLoadError"))).toBeVisible();
    await screen.getByRole("button", { name: t("common.retry") }).click();
    await expect.element(screen.getByRole("link", { name: "Recovered" })).toBeVisible();
  });

  it("opens the create dialog from the one header action", async () => {
    serveCommon();
    worker.use(http.get("*/api/v1/albums", () => HttpResponse.json({ total: 0, albums: [] })));

    const screen = await renderAlbums();
    await screen.getByRole("button", { name: t("collections.newAlbum") }).click();

    await expect
      .element(page.getByRole("dialog", { name: t("collections.newAlbum") }))
      .toBeVisible();
  });
});
