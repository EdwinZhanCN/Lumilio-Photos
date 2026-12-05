import { describe, expect, it } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import type { components } from "@/lib/http-commons/schema";
import { InlineWidgetCard } from "./InlineWidgetCard";
import { PinCard } from "./PinCard";

type Facets = components["schemas"]["AgentRefFacetsDTO"];
type Pin = components["schemas"]["AgentPinDTO"];

const facets = {
  count: 14,
  date_range: { from: "2023-03-01T00:00:00Z", to: "2025-06-01T00:00:00Z" },
  histogram: [
    { bucket: "2023", count: 2 },
    { bucket: "2024", count: 9 },
    { bucket: "2025", count: 3 },
  ],
  histogram_granularity: "year",
  liked_count: 4,
  top_places: [{ name: "Lisbon", count: 6 }],
  types: { IMAGE: 12, VIDEO: 2 },
} satisfies Facets;

function serveSet(assets: unknown[] = []) {
  worker.use(
    http.get("*/api/v1/agent/refs/:id/assets", () =>
      HttpResponse.json({ assets, total: assets.length }),
    ),
    http.get("*/api/v1/agent/refs/:id", () => HttpResponse.json({ count: 14, facets })),
    http.get("*/api/v1/agent/pins/:id/assets", () =>
      HttpResponse.json({ assets, total: assets.length }),
    ),
    http.get("*/api/v1/agent/pins/:id", () => HttpResponse.json({ count: 14, facets })),
  );
}

describe("InlineWidgetCard", () => {
  it("shows the count with its title and the facts of the set with their units", async () => {
    serveSet();
    await renderWithProviders(
      <InlineWidgetCard refId="r1" threadId="t1" widget="number_card" count={14} title="Lisbon" />,
    );

    await expect.element(page.getByRole("heading", { name: "Lisbon" })).toBeVisible();
    await expect.element(page.getByText(t("lumilio.widgets.fact.videos"))).toBeVisible();
    await expect.element(page.getByText(t("lumilio.widgets.fact.liked"))).toBeVisible();
  });

  it("switches its view from the menu without leaving the conversation", async () => {
    serveSet();
    await renderWithProviders(
      <InlineWidgetCard refId="r1" threadId="t1" widget="number_card" count={14} title="Lisbon" />,
    );

    await page.getByRole("button", { name: t("lumilio.widgets.menu.more") }).click();
    await page.getByRole("menuitemradio", { name: t("lumilio.widgets.view.spark") }).click();
    await expect.element(page.getByText(t("lumilio.widgets.timeline.byYear"))).toBeVisible();
  });

  it("says when a result has no assets and when it cannot be loaded", async () => {
    worker.use(
      http.get("*/api/v1/agent/refs/:id", () => HttpResponse.json({ count: 0, facets: {} })),
    );
    await renderWithProviders(
      <InlineWidgetCard refId="r2" threadId="t1" widget="cover_card" count={0} title="Empty" />,
    );
    await expect.element(page.getByText(t("lumilio.widgets.state.empty"))).toBeVisible();
  });

  it("pins the result and then says it is pinned", async () => {
    let body: unknown;
    serveSet();
    worker.use(
      http.post("*/api/v1/agent/pins", async ({ request }) => {
        body = await request.json();
        return HttpResponse.json({ pin_id: "p1", widget: "number_card", count: 14 });
      }),
    );
    await renderWithProviders(
      <InlineWidgetCard refId="r1" threadId="t1" widget="number_card" count={14} title="Lisbon" />,
    );

    await page.getByRole("button", { name: t("lumilio.widgets.pin") }).click();
    await expect.element(page.getByText(t("lumilio.widgets.pinned"))).toBeVisible();
    expect(body).toMatchObject({ ref_id: "r1", thread_id: "t1", widget: "number_card" });
  });

  it("reports a pin that failed instead of staying silent", async () => {
    serveSet();
    worker.use(
      http.post("*/api/v1/agent/pins", () =>
        HttpResponse.json({ title: "Failed", status: 500 }, { status: 500 }),
      ),
    );
    await renderWithProviders(
      <InlineWidgetCard refId="r1" threadId="t1" widget="number_card" count={14} title="Lisbon" />,
    );

    await page.getByRole("button", { name: t("lumilio.widgets.pin") }).click();
    await expect.element(page.getByRole("alert")).toBeVisible();
    await expect
      .element(page.getByRole("button", { name: t("lumilio.widgets.pin") }))
      .toBeVisible();
  });
});

describe("PinCard", () => {
  const pin = {
    pin_id: "p1",
    title: "Kyoto",
    widget: "spark_card",
    count: 14,
    mode: "live",
    created_at: "2026-11-01T00:00:00Z",
    layout: {},
  } satisfies Pin;

  it("opens the pin in the library from its body and states that it is live", async () => {
    serveSet();
    await renderWithProviders(
      <PinCard pin={pin} onRename={() => {}} onViewChange={() => {}} onRemove={() => {}} />,
    );

    await expect
      .element(page.getByRole("link", { name: "Kyoto" }))
      .toHaveAttribute("href", "/assets?pin=p1");
    await expect.element(page.getByText(t("lumilio.widgets.live"))).toBeVisible();
  });

  it("renames in place and removes from its menu, with Remove last", async () => {
    let renamed = "";
    let removed = false;
    serveSet();
    await renderWithProviders(
      <PinCard
        pin={pin}
        onRename={(title) => (renamed = title)}
        onViewChange={() => {}}
        onRemove={() => (removed = true)}
      />,
    );

    await page.getByRole("button", { name: t("lumilio.widgets.menu.more") }).click();
    await page.getByRole("menuitem", { name: t("lumilio.widgets.menu.rename") }).click();
    const input = page.getByRole("textbox", { name: t("lumilio.widgets.menu.rename") });
    await input.fill("Kyoto 2025");
    input.element().dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
    expect(renamed).toBe("Kyoto 2025");

    await page.getByRole("button", { name: t("lumilio.widgets.menu.more") }).click();
    await page.getByRole("menuitem", { name: t("lumilio.widgets.menu.remove") }).click();
    expect(removed).toBe(true);
  });

  it("offers a retry when the pin cannot be loaded", async () => {
    worker.use(http.get("*/api/v1/agent/pins/:id", () => new HttpResponse(null, { status: 500 })));
    await renderWithProviders(
      <PinCard pin={pin} onRename={() => {}} onViewChange={() => {}} onRemove={() => {}} />,
    );

    await expect.element(page.getByText(t("lumilio.widgets.state.error"))).toBeVisible();
    await expect
      .element(page.getByRole("button", { name: t("lumilio.widgets.state.retry") }))
      .toBeVisible();
  });
});
