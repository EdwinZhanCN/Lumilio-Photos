import "@/styles/App.css";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { EventsIndexFlow } from "./EventsIndexFlow";

const day = (month: number, d: number) => Date.UTC(2025, month - 1, d, 12) * 1000;

function serveCommon() {
  worker.use(
    http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })),
    http.get("*/api/v1/events/rebuild/status", () => HttpResponse.json({ pending: false })),
    http.get("*/api/v1/assets/:id/thumbnail", () => new HttpResponse(null, { status: 204 })),
  );
}

function renderEvents() {
  return renderWithProviders(
    <MemoryRouter initialEntries={["/collections/events"]}>
      <Routes>
        <Route path="/collections/events" element={<EventsIndexFlow />} />
        <Route path="/collections/events/:eventId" element={<p>Event opened</p>} />
      </Routes>
    </MemoryRouter>,
    { router: false },
  );
}

describe("Events index", () => {
  it("titles each contact sheet by its dates and never by the word Event", async () => {
    serveCommon();
    worker.use(
      http.get("*/api/v1/events", () =>
        HttpResponse.json({
          events: [
            {
              event_id: "e1",
              start_at: day(6, 12),
              end_at: day(6, 14),
              timezone: "UTC",
              cover_asset_id: "a1",
              media_count: 86,
              displayable_count: 86,
            },
            {
              event_id: "e2",
              start_at: day(10, 18),
              end_at: day(10, 18),
              timezone: "UTC",
              title_override: "Chicago weekend",
              media_count: 41,
              displayable_count: 41,
            },
          ],
        }),
      ),
    );

    const screen = await renderEvents();

    const first = new Intl.DateTimeFormat(undefined, {
      day: "numeric",
      month: "long",
      year: "numeric",
      timeZone: "UTC",
    }).formatRange(new Date(day(6, 12) / 1000), new Date(day(6, 14) / 1000));
    await expect
      .element(screen.getByRole("link", { name: first }))
      .toHaveAttribute("href", "/collections/events/e1");
    await expect.element(screen.getByRole("link", { name: "Chicago weekend" })).toBeVisible();
    // The named Event moves its dates to the caption line.
    await expect.element(screen.getByText("18", { exact: false }).first()).toBeVisible();
    await expect
      .element(screen.getByRole("link", { name: "Event", exact: true }))
      .not.toBeInTheDocument();
    // A count carries its unit.
    await expect.element(screen.getByText(t("events.assetCount", { count: 86 }))).toBeVisible();
  });

  it("says so, with one action, when there are no Events", async () => {
    serveCommon();
    worker.use(http.get("*/api/v1/events", () => HttpResponse.json({ events: [] })));

    const screen = await renderEvents();

    await expect.element(screen.getByText(t("events.emptyTitle"))).toBeVisible();
    await expect.element(screen.getByRole("button", { name: t("events.rebuild") })).toBeVisible();
  });

  it("shows the failure with a retry path that recovers", async () => {
    serveCommon();
    let calls = 0;
    worker.use(
      http.get("*/api/v1/events", () => {
        calls += 1;
        if (calls === 1) return HttpResponse.json({ title: "Failed" }, { status: 500 });
        return HttpResponse.json({
          events: [
            {
              event_id: "e3",
              start_at: day(5, 3),
              end_at: day(5, 3),
              timezone: "UTC",
              media_count: 3,
            },
          ],
        });
      }),
    );

    const screen = await renderEvents();

    await expect.element(screen.getByText(t("events.loadError"))).toBeVisible();
    await screen.getByRole("button", { name: t("common.retry") }).click();
    await expect.element(screen.getByRole("list")).toBeVisible();
  });
});
