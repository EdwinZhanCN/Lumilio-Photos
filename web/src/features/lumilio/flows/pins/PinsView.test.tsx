import { describe, expect, it } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { PinsView } from "./PinsView";

const pins = [
  { pin_id: "p1", title: "Kyoto", widget: "number_card", count: 14, mode: "frozen" },
  { pin_id: "p2", title: "Lisbon", widget: "number_card", count: 3, mode: "live" },
];

function serveSets() {
  worker.use(
    http.get("*/api/v1/agent/pins/:id/assets", () => HttpResponse.json({ assets: [], total: 0 })),
    http.get("*/api/v1/agent/pins/:id", () => HttpResponse.json({ count: 14, facets: {} })),
  );
}

describe("PinsView", () => {
  it("says what pinning is for when nothing is pinned", async () => {
    worker.use(http.get("*/api/v1/agent/pins", () => HttpResponse.json([])));
    await renderWithProviders(<PinsView />);

    await expect
      .element(page.getByRole("heading", { name: t("shell.nav.pinboard") }))
      .toBeVisible();
    await expect.element(page.getByText(t("lumilio.pins.emptyTitle"))).toBeVisible();
    await expect.element(page.getByText(t("lumilio.pins.empty"))).toBeVisible();
  });

  it("offers a retry when the pins cannot be loaded", async () => {
    let attempts = 0;
    worker.use(
      http.get("*/api/v1/agent/pins", () => {
        attempts += 1;
        return attempts === 1
          ? HttpResponse.json({ title: "Failed", status: 500 }, { status: 500 })
          : HttpResponse.json(pins);
      }),
    );
    serveSets();
    await renderWithProviders(<PinsView />);

    await expect.element(page.getByText(t("lumilio.pins.loadFailed"))).toBeVisible();
    await page.getByRole("button", { name: t("common.retry") }).click();
    await expect.element(page.getByRole("heading", { name: "Kyoto" })).toBeVisible();
  });

  it("lists every pin and waits five seconds, with Undo, before removing one", async () => {
    let deleted = false;
    worker.use(
      http.get("*/api/v1/agent/pins", () => HttpResponse.json(pins)),
      http.delete("*/api/v1/agent/pins/:id", () => {
        deleted = true;
        return new HttpResponse(null, { status: 204 });
      }),
    );
    serveSets();
    await renderWithProviders(<PinsView />);

    await expect.element(page.getByRole("heading", { name: "Kyoto" })).toBeVisible();
    await expect.element(page.getByRole("heading", { name: "Lisbon" })).toBeVisible();

    await page
      .getByRole("button", { name: t("lumilio.widgets.menu.more") })
      .first()
      .click();
    await page.getByRole("menuitem", { name: t("lumilio.widgets.menu.remove") }).click();
    await expect.element(page.getByRole("button", { name: t("common.undo") })).toBeVisible();
    expect(page.getByRole("heading", { name: "Kyoto" }).elements()).toHaveLength(0);

    await page.getByRole("button", { name: t("common.undo") }).click();
    await expect.element(page.getByRole("heading", { name: "Kyoto" })).toBeVisible();
    expect(deleted).toBe(false);
  });
});
