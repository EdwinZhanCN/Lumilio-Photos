import { describe, expect, it } from "vite-plus/test";
import { Routes, Route } from "react-router-dom";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { MusicPlayerProvider } from "../../state/MusicPlayerProvider";
import MusicAlbumDetailsFlow from "./MusicAlbumDetailsFlow";

async function renderAlbum(album: unknown) {
  worker.use(http.get("*/api/v1/music/albums/album", () => HttpResponse.json(album as object)));
  return renderWithProviders(
    <MusicPlayerProvider>
      <Routes>
        <Route path="/music/albums/:albumId" element={<MusicAlbumDetailsFlow />} />
      </Routes>
    </MusicPlayerProvider>,
    { route: "/music/albums/album" },
  );
}

describe("Music Album page", () => {
  it("opens with the Music Album label, the title, and one Play button", async () => {
    const screen = await renderAlbum({
      album_id: "album",
      title: "Chamber",
      artists: [{ artist_id: "x", display_name: "khoi" }],
      release_date: "2024-05-01",
      release_precision: "year",
      tracks: [
        { track_id: "t1", title: "One", disc_number: 1, track_number: 1, duration: 61 },
        { track_id: "t2", title: "Two", disc_number: 2, track_number: 1, duration: 62 },
      ],
    });
    await expect.element(screen.getByRole("heading", { name: "Chamber" })).toBeVisible();
    await expect.element(screen.getByText(t("music.album.label"), { exact: true })).toBeVisible();
    await expect.element(screen.getByText("2024")).toBeVisible();
    await expect
      .element(screen.getByRole("button", { name: t("music.actions.playAlbum"), exact: true }))
      .toBeVisible();
    await expect.element(screen.getByText(t("music.album.disc", { number: 1 }))).toBeVisible();
    await expect.element(screen.getByText(t("music.album.disc", { number: 2 }))).toBeVisible();
    expect(screen.getByRole("img").elements().length).toBeGreaterThanOrEqual(1);
  });

  it("says so when the release has no available tracks", async () => {
    const screen = await renderAlbum({ album_id: "album", title: "Empty", tracks: [] });
    await expect.element(screen.getByText(t("music.album.emptyTracks"))).toBeVisible();
  });

  it("reports a load failure", async () => {
    worker.use(
      http.get("*/api/v1/music/albums/album", () =>
        HttpResponse.json(
          { type: "about:blank", title: "Fixture error", status: 500 },
          { status: 500, headers: { "Content-Type": "application/problem+json" } },
        ),
      ),
    );
    const screen = await renderWithProviders(
      <MusicPlayerProvider>
        <Routes>
          <Route path="/music/albums/:albumId" element={<MusicAlbumDetailsFlow />} />
        </Routes>
      </MusicPlayerProvider>,
      { route: "/music/albums/album" },
    );
    await expect.element(screen.getByRole("alert")).toBeVisible();
  });
});
