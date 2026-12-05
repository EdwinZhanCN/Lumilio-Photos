import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { seedSession } from "@test/session";
import { t } from "@test/i18n";
import PlacesFlow from "./PlacesFlow";

describe("PlacesFlow", () => {
  it("renders named places as cover tiles with qualifier captions and counts", async () => {
    seedSession({ user_id: 2, username: "maya", role: "user" });
    worker.use(
      http.get("*/api/v1/locations/places", () =>
        HttpResponse.json({
          places: [
            {
              place_key: "key-kyoto",
              name: "Kyoto",
              region: "Kyoto Prefecture",
              country: "Japan",
              asset_count: 18,
              cover_asset_id: "a1",
              centroid_latitude: 35.01,
              centroid_longitude: 135.76,
            },
          ],
          total: 1,
          limit: 60,
          offset: 0,
          geocoding_enabled: true,
        }),
      ),
      http.get("*/api/v1/assets/:id/thumbnail", () => new HttpResponse(null, { status: 204 })),
    );

    const screen = await renderWithProviders(<PlacesFlow />, { auth: true });

    await expect
      .element(screen.getByRole("heading", { name: t("shell.nav.places") }))
      .toBeVisible();
    await expect
      .element(screen.getByRole("link", { name: /Kyoto/ }))
      .toHaveAttribute("href", "/collections/places/key-kyoto");
    await expect.element(screen.getByText("Kyoto Prefecture, Japan")).toBeVisible();
  });

  it("explains when reverse geocoding is turned off and links admins to Server settings", async () => {
    seedSession({ user_id: 1, username: "admin", role: "admin" });
    worker.use(
      http.get("*/api/v1/locations/places", () =>
        HttpResponse.json({
          places: [],
          total: 0,
          limit: 60,
          offset: 0,
          geocoding_enabled: false,
        }),
      ),
    );

    const screen = await renderWithProviders(<PlacesFlow />, { auth: true });

    await expect.element(screen.getByText(t("collections.places.geocodingOffTitle"))).toBeVisible();
    await expect
      .element(screen.getByRole("link", { name: t("collections.places.openServerSettings") }))
      .toHaveAttribute("href", "/settings/server");
  });
});
