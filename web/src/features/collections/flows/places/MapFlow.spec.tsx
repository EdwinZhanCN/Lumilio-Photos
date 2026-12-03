import "@/styles/App.css";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { assetFixture } from "@test/assets";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import MapFlow from "./MapFlow";

function renderPlaces() {
  return renderWithProviders(
    <MemoryRouter initialEntries={["/collections/map"]}>
      <Routes>
        <Route path="/collections/map" element={<MapFlow />} />
      </Routes>
    </MemoryRouter>,
    { router: false },
  );
}

// A map point is the whole located Asset.
const point = (id: string, offset: number) =>
  assetFixture({
    asset_id: id,
    gps_latitude: 37.7749 + offset,
    gps_longitude: -122.4194 + offset,
    original_filename: `${id}.jpg`,
    taken_time: "2026-02-09T08:30:00Z",
  });

function serve(points: ReturnType<typeof point>[], clusters: object[] = []) {
  worker.use(
    http.get("*/api/v1/locations/clusters", () =>
      HttpResponse.json({ clusters, limit: 100, offset: 0, total: clusters.length }),
    ),
    http.get("*/api/v1/assets/map-points", () =>
      HttpResponse.json({ points, limit: 1000, offset: 0, total: points.length }),
    ),
    http.get("*/api/v1/assets/:id/thumbnail", () => new HttpResponse(null, { status: 404 })),
  );
}

describe("Places", () => {
  it("says so when no asset has a location", async () => {
    serve([]);
    const screen = await renderPlaces();
    await expect
      .element(screen.getByRole("heading", { name: t("collections.places.emptyTitle") }))
      .toBeVisible();
  });

  it("filters the panel to a selected cluster and clears it with its chip", async () => {
    serve(
      [point("a", 0), point("b", 0.00001), point("c", 0.00002), point("far", 0.5)],
      [
        {
          cluster_id: "c1",
          centroid_latitude: 37.7749,
          centroid_longitude: -122.4194,
          photo_count: 4,
          geocode_status: "resolved",
          city: "San Francisco",
        },
      ],
    );
    const screen = await renderPlaces();

    await expect
      .element(screen.getByRole("heading", { name: t("collections.places.panel.visibleTitle") }))
      .toBeVisible();

    await screen.getByRole("button", { name: t("assets.map.markerLabel", { count: 3 }) }).click();

    await expect
      .element(screen.getByRole("heading", { name: t("collections.places.panel.selectedTitle") }))
      .toBeVisible();
    await expect.element(screen.getByText("San Francisco")).toBeVisible();
    await expect.element(screen.getByText(t("collections.places.panel.latitude"))).toBeVisible();

    await screen
      .getByRole("button", { name: t("collections.places.panel.clearSelection") })
      .click();
    await expect
      .element(screen.getByRole("heading", { name: t("collections.places.panel.visibleTitle") }))
      .toBeVisible();
  });

  it("shows the failure in the panel with a retry when the map points cannot load", async () => {
    worker.use(
      http.get("*/api/v1/locations/clusters", () =>
        HttpResponse.json({ clusters: [{ cluster_id: "c1" }], total: 1 }),
      ),
      http.get("*/api/v1/assets/map-points", () =>
        HttpResponse.json({ title: "Failed" }, { status: 500 }),
      ),
    );
    const screen = await renderPlaces();
    await expect.element(screen.getByText(t("collectionState.error.title"))).toBeVisible();
    await expect
      .element(screen.getByRole("button", { name: t("common.retry"), exact: true }))
      .toBeVisible();
  });
});
