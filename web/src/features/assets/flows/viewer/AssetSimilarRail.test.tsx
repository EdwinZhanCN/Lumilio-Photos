import { useState } from "react";
import { describe, expect, it, vi } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import type { Asset } from "@/lib/assets/types";
import type { components } from "@/lib/http-commons/schema";
import { AssetSimilarRail } from "./AssetSimilarRail";
import { assetFixture } from "@test/assets";

type CapabilitiesResponse = components["schemas"]["CapabilitiesResponseDTO"];
type SearchAssetsResponse = components["schemas"]["SearchAssetsResponseDTO"];

const queryAssetId = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa";
const inCarouselId = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb";
const outsideId = "cccccccc-cccc-cccc-cccc-cccccccccccc";

const capabilities: CapabilitiesResponse = {
  ml: {
    discovery_state: "healthy",
    discovered_node_count: 1,
    active_node_count: 1,
    connecting_node_count: 0,
    unavailable_node_count: 0,
    pending_node_count: 0,
    incompatible_node_count: 0,
    tasks: {
      semantic_image_embed: { enabled: true, available: true },
      semantic_text_embed: { enabled: true, available: true },
      bioclip_classify: { enabled: false, available: false },
      ocr: { enabled: false, available: false },
      face_recognition: { enabled: false, available: false },
    },
  },
  llm: { availability: "disabled", agent_enabled: false, configured: false },
};

const searchResponse: SearchAssetsResponse = {
  result_items: [
    {
      type: "media_item",
      id: `media:${inCarouselId}`,
      media_item: {
        media_item_id: inCarouselId,
        media_kind: "photo",
        composition: {
          component_count: 1,
          has_raw: false,
          has_jpeg: true,
          has_edited: false,
          has_live_motion: false,
        },
        primary_asset: assetFixture({
          asset_id: inCarouselId,
          original_filename: "in-carousel.jpg",
          type: "PHOTO",
        }),
      },
    },
    {
      type: "media_item",
      id: `media:${outsideId}`,
      media_item: {
        media_item_id: outsideId,
        media_kind: "photo",
        composition: {
          component_count: 1,
          has_raw: false,
          has_jpeg: true,
          has_edited: false,
          has_live_motion: false,
        },
        primary_asset: assetFixture({
          asset_id: outsideId,
          original_filename: "outside.jpg",
          type: "PHOTO",
        }),
      },
    },
  ],
  results_total_visible: 2,
  top_items: [],
  top_results_meta: { enabled: true, degraded: false, source_types: ["embedding"] },
  limit: 20,
  offset: 0,
};

function serve(onSearch: () => void) {
  worker.use(
    http.get("*/api/v1/capabilities", () => HttpResponse.json(capabilities)),
    http.get("*/api/v1/assets/:id/thumbnail", () => new HttpResponse(null, { status: 200 })),
    http.post("*/api/v1/assets/search", () => {
      onSearch();
      return HttpResponse.json(searchResponse);
    }),
  );
}

const carouselAssets: Asset[] = [
  assetFixture({ asset_id: queryAssetId, original_filename: "query.jpg", type: "PHOTO" }),
  assetFixture({ asset_id: inCarouselId, original_filename: "in-carousel.jpg", type: "PHOTO" }),
];

describe("AssetSimilarRail", () => {
  it("does not fetch until opened", async () => {
    let searches = 0;
    serve(() => {
      searches += 1;
    });
    await renderWithProviders(
      <AssetSimilarRail
        open={false}
        queryAssetId={queryAssetId}
        carouselAssets={carouselAssets}
        onNavigate={vi.fn()}
        onClose={vi.fn()}
      />,
    );
    expect(searches).toBe(0);
  });

  it("fetches when opened and exposes a main-library see-all link", async () => {
    let searches = 0;
    serve(() => {
      searches += 1;
    });
    const screen = await renderWithProviders(
      <AssetSimilarRail
        open
        queryAssetId={queryAssetId}
        carouselAssets={carouselAssets}
        onNavigate={vi.fn()}
        onClose={vi.fn()}
      />,
    );
    await expect.element(screen.getByRole("button", { name: "in-carousel.jpg" })).toBeVisible();
    expect(searches).toBe(1);
    await expect
      .element(screen.getByRole("link", { name: t("assets.mediaViewer.similarSeeAll") }))
      .toHaveAttribute("href", `/assets?similar=${queryAssetId}`);
  });

  it("does not prefetch when the closed rail's query asset changes", async () => {
    let searches = 0;
    serve(() => {
      searches += 1;
    });
    function Harness() {
      const [id, setId] = useState(queryAssetId);
      return (
        <>
          <button type="button" onClick={() => setId(outsideId)}>
            next-slide
          </button>
          <AssetSimilarRail
            open={false}
            queryAssetId={id}
            carouselAssets={carouselAssets}
            onNavigate={vi.fn()}
            onClose={vi.fn()}
          />
        </>
      );
    }
    const screen = await renderWithProviders(<Harness />);
    await screen.getByRole("button", { name: "next-slide" }).click();
    expect(searches).toBe(0);
  });
});
