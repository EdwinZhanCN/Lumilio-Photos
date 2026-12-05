import { describe, expect, it } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { IslandResultBody } from "./IslandResultBody";

describe("IslandResultBody", () => {
  it("pins a result directly from the island and offers an Open link to the pinned assets", async () => {
    let posted: unknown;
    worker.use(
      http.get("*/api/v1/agent/refs/:id/assets", () =>
        HttpResponse.json({
          assets: [{ asset_id: "a1" }, { asset_id: "a2" }],
          total: 2,
        }),
      ),
      http.get("*/api/v1/assets/:id/thumbnail", () => new HttpResponse(null, { status: 204 })),
      http.post("*/api/v1/agent/pins", async ({ request }) => {
        posted = await request.json();
        return HttpResponse.json({ pin_id: "pin-99", widget: "cover_card", count: 2 });
      }),
    );

    await renderWithProviders(
      <IslandResultBody
        block={{
          id: "w1",
          kind: "widget",
          refId: "ref-1",
          widget: "cover_card",
          count: 2,
          title: "Kyoto",
        }}
        threadId="thread-1"
        onNavigate={() => {}}
        onOpenPanel={() => {}}
      />,
    );

    await page.getByRole("button", { name: t("lumilio.widgets.pin") }).click();
    await expect.element(page.getByText(t("lumilio.widgets.pinned"))).toBeVisible();
    expect(posted).toMatchObject({
      ref_id: "ref-1",
      thread_id: "thread-1",
      title: "Kyoto",
      widget: "cover_card",
    });

    await expect
      .element(page.getByRole("link", { name: t("shell.nav.pinboard") }))
      .toHaveAttribute("href", "/collections/pinboard");
    await expect
      .element(page.getByRole("link", { name: t("lumilio.island.openAssets") }))
      .toHaveAttribute("href", "/assets?pin=pin-99");
  });
});
