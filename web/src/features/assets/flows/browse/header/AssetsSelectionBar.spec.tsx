import { describe, expect, it, vi } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import type { Asset } from "@/lib/assets/types";
import type { BrowseItem } from "../../../types";
import { AssetBrowserScope } from "../selection/AssetBrowserScope";
import { AssetsSelectionBar } from "./AssetsSelectionBar";

// Selection-bar flow spec: no gallery/WASM. The selection is seeded through the
// real AssetBrowserScope; browse-scope and album lookups run against MSW. The
// subject is the bar's bulk-action orchestration (context resolution, the
// confirmation gate for irreversible actions, immediate reversible actions), so
// no child components are mocked.
const browseItems: BrowseItem[] = [
  {
    type: "media_item",
    id: "media:media-1",
    mediaItemId: "media-1",
    asset: { asset_id: "asset-1" } as Asset,
  },
];

function serveBootstrap() {
  worker.use(
    http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })),
    http.get("*/api/v1/albums", () => HttpResponse.json({ albums: [] })),
  );
}

const HIDE_ALL = [
  "set-rating",
  "set-liked",
  "stack-selected",
  "add-tags",
  "add-to-album",
  "download",
  "delete-assets",
] as const;

function renderBar(node: React.ReactNode, selectedIds = ["media:media-1"]) {
  serveBootstrap();
  return renderWithProviders(
    <AssetBrowserScope
      scopeId="selection-bar-spec"
      initialSelection={{ enabled: true, selectedIds }}
    >
      {node}
    </AssetBrowserScope>,
  );
}

describe("AssetsSelectionBar", () => {
  it("shows the count and runs a custom action with the resolved selection", async () => {
    const onRun = vi.fn();
    const screen = await renderBar(
      <AssetsSelectionBar
        browseItems={browseItems}
        hiddenBulkActions={[...HIDE_ALL]}
        bulkActions={[{ id: "custom-action", label: "Custom action", onRun }]}
      />,
    );

    await expect
      .element(screen.getByText(t("selection.count", { count: 1 })))
      .toBeVisible();
    await screen.getByRole("button", { name: "Custom action" }).click();

    await vi.waitFor(() => {
      expect(onRun).toHaveBeenCalledWith(
        expect.objectContaining({
          selectedItemCount: 1,
          affectedAssetCount: 1,
          selectedAssetIds: ["asset-1"],
        }),
      );
    });
  });

  it("gates a confirmation-required action behind its dialog", async () => {
    const onRun = vi.fn();
    const screen = await renderBar(
      <AssetsSelectionBar
        browseItems={browseItems}
        hiddenBulkActions={[...HIDE_ALL]}
        bulkActions={[
          {
            id: "confirm-action",
            label: "Confirm action",
            requiresConfirmation: true,
            confirmationTitle: "Run confirmed action?",
            onRun,
          },
        ]}
      />,
    );

    await screen.getByRole("button", { name: "Confirm action" }).click();
    await expect.element(screen.getByText("Run confirmed action?")).toBeVisible();
    expect(onRun).not.toHaveBeenCalled();

    await screen
      .getByRole("dialog")
      .getByRole("button", { name: t("common.confirm"), exact: true })
      .click();
    await vi.waitFor(() => expect(onRun).toHaveBeenCalledOnce());
  });

  it("names a destructive action on its confirm button and keeps it behind a dialog", async () => {
    const onRun = vi.fn();
    const screen = await renderBar(
      <AssetsSelectionBar
        browseItems={browseItems}
        hiddenBulkActions={[...HIDE_ALL]}
        bulkActions={[
          {
            id: "delete-permanently",
            label: "Delete permanently",
            tone: "danger",
            requiresConfirmation: true,
            confirmationTitle: "Delete 1 asset permanently?",
            onRun,
          },
        ]}
      />,
    );

    await screen.getByRole("button", { name: "Delete permanently" }).click();
    await expect.element(screen.getByText("Delete 1 asset permanently?")).toBeVisible();
    expect(onRun).not.toHaveBeenCalled();
    await screen
      .getByRole("alertdialog")
      .getByRole("button", { name: "Delete permanently", exact: true })
      .click();
    await vi.waitFor(() => expect(onRun).toHaveBeenCalledOnce());
  });

  it("moves the selection to Trash at once, with no confirmation", async () => {
    const trashed: unknown[] = [];
    worker.use(
      http.post("*/api/v1/assets/trash", async ({ request }) => {
        trashed.push(await request.json());
        return HttpResponse.json({});
      }),
    );
    const screen = await renderBar(<AssetsSelectionBar browseItems={browseItems} />);

    await screen.getByRole("button", { name: t("assets.assetsPageHeader.actions.title") }).click();
    await screen
      .getByRole("menuitem", { name: t("assets.assetsPageHeader.actions.deleteSelected") })
      .click();

    await vi.waitFor(() => expect(trashed).toEqual([{ asset_ids: ["asset-1"] }]));
    expect(screen.getByRole("alertdialog").elements()).toEqual([]);
  });
});
