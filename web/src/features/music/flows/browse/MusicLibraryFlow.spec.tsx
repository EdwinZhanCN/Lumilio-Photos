import { describe, expect, it, vi } from "vite-plus/test";
import { Routes, Route, useLocation } from "react-router-dom";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { MusicPlayerProvider } from "../../state/MusicPlayerProvider";
import MusicLibraryFlow from "./MusicLibraryFlow";

function Where() {
  const location = useLocation();
  return <output aria-label="Location">{`${location.pathname}${location.search}`}</output>;
}

async function renderMusic(route: string) {
  return renderWithProviders(
    <MusicPlayerProvider>
      <Routes>
        <Route path="/music" element={<MusicLibraryFlow />} />
      </Routes>
      <Where />
    </MusicPlayerProvider>,
    { route },
  );
}

const noLiked = http.get("*/api/v1/music/tracks", ({ request }) => {
  const params = new URL(request.url).searchParams;
  return HttpResponse.json({ items: [], total: params.get("liked_only") === "true" ? 2 : 0 });
});

describe("Music page", () => {
  it("lists Liked tracks as the first row of Playlists", async () => {
    worker.use(
      noLiked,
      http.get("*/api/v1/music/playlists", () =>
        HttpResponse.json({
          items: [{ playlist_id: "p1", title: "Evening", entry_count: 3, revision: 1 }],
          total: 1,
        }),
      ),
    );
    const screen = await renderMusic("/music");
    await expect.element(screen.getByRole("link", { name: "Evening", exact: true })).toBeVisible();
    const names = screen
      .getByRole("row")
      .elements()
      .map((row) => row.textContent ?? "");
    expect(names[1]).toContain(t("music.quickStart.liked"));
    expect(names[2]).toContain("Evening");
    await expect
      .element(screen.getByRole("tab", { name: t("music.views.playlists") }))
      .toBeVisible();
  });

  it("says there are no Tracks yet in one sentence and offers no filter to clear", async () => {
    worker.use(http.get("*/api/v1/music/tracks", () => HttpResponse.json({ items: [], total: 0 })));
    const screen = await renderMusic("/music?view=tracks");
    await expect.element(screen.getByText(t("music.tracks.emptyDescription"))).toBeVisible();
    expect(
      screen.getByRole("button", { name: t("collectionState.filteredEmpty.clear") }).elements(),
    ).toHaveLength(0);
  });

  it("shows the search as a removable chip and clears it from the URL", async () => {
    const queries: Array<string | null> = [];
    worker.use(
      http.get("*/api/v1/music/tracks", ({ request }) => {
        queries.push(new URL(request.url).searchParams.get("query"));
        return HttpResponse.json({ items: [], total: 0 });
      }),
    );
    const screen = await renderMusic("/music?view=tracks&q=moon");
    await expect.element(screen.getByText(t("music.filtered.title"))).toBeVisible();
    await screen
      .getByRole("button", { name: t("music.filter.removeQuery", { query: "moon" }) })
      .click();
    await expect.element(screen.getByLabelText("Location")).toHaveTextContent("/music?view=tracks");
    await vi.waitFor(() => expect(queries.at(-1)).toBe(""));
  });

  it("reports a failed load with a way to retry", async () => {
    let calls = 0;
    worker.use(
      http.get("*/api/v1/music/albums", () => {
        calls++;
        return calls === 1
          ? HttpResponse.json(
              { type: "about:blank", title: "Fixture error", status: 503 },
              { status: 503, headers: { "Content-Type": "application/problem+json" } },
            )
          : HttpResponse.json({ items: [], total: 0 });
      }),
    );
    const screen = await renderMusic("/music?view=albums");
    await expect.element(screen.getByRole("alert")).toBeVisible();
    await screen.getByRole("button", { name: t("common.retry"), exact: true }).click();
    await expect.element(screen.getByText(t("music.albums.emptyTitle"))).toBeVisible();
  });

  it("draws albums as cover tiles and artists as a table", async () => {
    worker.use(
      http.get("*/api/v1/music/albums", () =>
        HttpResponse.json({
          items: [
            {
              album_id: "a1",
              title: "Chamber",
              artists: [{ display_name: "khoi", artist_id: "x" }],
            },
          ],
          total: 1,
        }),
      ),
      http.get("*/api/v1/music/artists", () =>
        HttpResponse.json({
          items: [{ artist_id: "x", display_name: "khoi", album_count: 1, track_count: 4 }],
          total: 1,
        }),
      ),
    );
    const screen = await renderMusic("/music?view=albums");
    await expect.element(screen.getByRole("link", { name: "Chamber", exact: true })).toBeVisible();
    await screen.getByRole("tab", { name: t("music.views.artists") }).click();
    await expect
      .element(screen.getByRole("columnheader", { name: t("music.columns.artist") }))
      .toBeVisible();
    await expect.element(screen.getByRole("link", { name: "khoi", exact: true })).toBeVisible();
  });
});
