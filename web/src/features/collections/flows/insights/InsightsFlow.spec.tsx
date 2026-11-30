import "@/styles/App.css";
import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import Insights from "./InsightsFlow";

function serve(overrides: Parameters<typeof worker.use> = []) {
  worker.use(
    ...overrides,
    http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })),
    http.get("*/api/v1/stats/focal-length", () =>
      HttpResponse.json({
        total: 30,
        data: [
          { focal_length: 35, count: 20 },
          { focal_length: 85, count: 10 },
        ],
      }),
    ),
    http.get("*/api/v1/stats/camera-lens", () =>
      HttpResponse.json({
        total: 30,
        data: [{ camera_model: "X-T5", lens_model: "XF35", count: 30 }],
      }),
    ),
    http.get("*/api/v1/stats/time-distribution", () =>
      HttpResponse.json({ type: "hourly", data: [{ value: 15, count: 4 }] }),
    ),
    http.get("*/api/v1/stats/available-years", () => HttpResponse.json({ years: [2025, 2024] })),
    http.get("*/api/v1/stats/daily-activity", ({ request }) => {
      const year = new URL(request.url).searchParams.get("year");
      return HttpResponse.json({
        data:
          year === "2025"
            ? [
                { date: "2025-01-01", count: 3 },
                { date: "2025-01-02", count: 2 },
              ]
            : [{ date: "2024-05-01", count: 1 }],
      });
    }),
  );
}

describe("Insights", () => {
  it("draws one neutral bar per row, scaled to the largest of its group", async () => {
    serve();

    const screen = await renderWithProviders(<Insights />);

    const widest = screen.getByRole("progressbar", { name: "X-T5" });
    await expect.element(widest).toHaveAttribute("aria-valuenow", "30");
    await expect.element(widest).toHaveAttribute("data-tone", "neutral");
    const focal = screen.getByRole("progressbar", {
      name: t("collections.insights.focalLengthValue", { value: 85 }),
    });
    await expect.element(focal).toHaveAttribute("aria-valuenow", "10");
    await expect.element(focal).toHaveAttribute("aria-valuemax", "20");
  });

  it("sums the days of each year", async () => {
    serve();

    const screen = await renderWithProviders(<Insights />);

    await expect
      .element(screen.getByRole("progressbar", { name: "2025" }))
      .toHaveAttribute("aria-valuenow", "5");
    await expect
      .element(screen.getByRole("progressbar", { name: "2024" }))
      .toHaveAttribute("aria-valuenow", "1");
  });

  it("states what is missing in a sentence instead of an empty chart", async () => {
    serve([
      http.get("*/api/v1/stats/focal-length", () => HttpResponse.json({ total: 0, data: [] })),
    ]);

    const screen = await renderWithProviders(<Insights />);

    await expect
      .element(screen.getByText(t("collections.insights.focalLengths.empty")))
      .toBeVisible();
  });

  it("shows a failed section with a retry while the others stay", async () => {
    serve([
      http.get("*/api/v1/stats/time-distribution", () =>
        HttpResponse.json({ title: "Failed" }, { status: 500 }),
      ),
    ]);

    const screen = await renderWithProviders(<Insights />);

    await expect.element(screen.getByText(t("collections.insights.loadError"))).toBeVisible();
    await expect.element(screen.getByRole("progressbar", { name: "X-T5" })).toBeVisible();
  });
});
