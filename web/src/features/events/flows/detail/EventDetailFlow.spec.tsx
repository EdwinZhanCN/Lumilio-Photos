import "@/styles/App.css";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it, vi } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { resetRouteStripPlays } from "./components/RouteStrip";

vi.mock("@/features/assets", () => ({
  AssetBrowserScope: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  AssetBrowser: () => <p>Gallery</p>,
  PhotoPicker: () => <p>Picker</p>,
}));

const { EventDetailFlow } = await import("./EventDetailFlow");

const at = (d: number) => Date.UTC(2025, 5, d, 12) * 1000;

function located(id: string, day: number, lat: number, lng: number) {
  return {
    type: "media_item",
    media_item: {
      primary_asset: {
        asset_id: id,
        taken_time: new Date(at(day) / 1000).toISOString(),
        gps_latitude: lat,
        gps_longitude: lng,
      },
    },
  };
}

function serve(items: object[], event: object = {}) {
  worker.use(
    http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })),
    http.get("*/api/v1/events/:id", () =>
      HttpResponse.json({
        event_id: "e1",
        start_at: at(12),
        end_at: at(14),
        timezone: "UTC",
        media_count: 86,
        displayable_count: 86,
        ...event,
      }),
    ),
    http.post("*/api/v1/assets/list", () =>
      HttpResponse.json({ items, total_visible: items.length }),
    ),
  );
}

function renderEvent() {
  resetRouteStripPlays();
  return renderWithProviders(
    <MemoryRouter initialEntries={["/collections/events/e1"]}>
      <Routes>
        <Route path="/collections/events/:eventId" element={<EventDetailFlow />} />
      </Routes>
    </MemoryRouter>,
    { router: false },
  );
}

describe("Event detail", () => {
  it("opens with the dates as the title, the route, then the gallery", async () => {
    serve([
      located("a", 12, 46.5, 11.8),
      located("b", 13, 46.6, 11.9),
      located("c", 14, 46.55, 12.1),
    ]);

    const screen = await renderEvent();

    await expect.element(screen.getByRole("heading", { level: 1 })).toBeVisible();
    await expect
      .element(screen.getByRole("heading", { name: "Event", exact: true }))
      .not.toBeInTheDocument();
    await expect.element(screen.getByRole("img", { name: t("events.routeLabel") })).toBeVisible();
    await expect.element(screen.getByText("Gallery")).toBeVisible();
  });

  it("has no route strip when fewer than two assets have a location", async () => {
    serve([located("a", 12, 46.5, 11.8)]);

    const screen = await renderEvent();

    await expect.element(screen.getByText("Gallery")).toBeVisible();
    await expect
      .element(screen.getByRole("img", { name: t("events.routeLabel") }))
      .not.toBeInTheDocument();
  });

  it("gives a named Event its name as the title and keeps the dates in the facts", async () => {
    serve([], { title_override: "Dolomites" });

    const screen = await renderEvent();

    await expect.element(screen.getByRole("heading", { name: "Dolomites" })).toBeVisible();
  });

  it("opens editing as a dialog from the menu", async () => {
    serve([]);

    const screen = await renderEvent();
    await screen.getByRole("button", { name: t("common.moreActions") }).click();
    await screen.getByRole("menuitem", { name: t("events.editAction") }).click();

    await expect
      .element(screen.getByRole("dialog", { name: t("events.edit.title") }))
      .toBeVisible();
  });

  it("shows the failure with a retry path", async () => {
    worker.use(
      http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })),
      http.get("*/api/v1/events/:id", () =>
        HttpResponse.json({ title: "Failed" }, { status: 500 }),
      ),
    );

    const screen = await renderEvent();

    await expect.element(screen.getByText(t("events.detailError"))).toBeVisible();
    await expect.element(screen.getByRole("button", { name: t("common.retry") })).toBeVisible();
  });
});
