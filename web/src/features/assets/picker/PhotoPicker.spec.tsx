import "@/styles/App.css";
import { describe, expect, it, vi } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { WorkerProvider } from "@/contexts/WorkerProvider";
import { PhotoPickerDialog } from "./PhotoPicker";

const item = (id: string) => ({
  type: "media_item",
  id: `media:${id}`,
  media_item: {
    media_item_id: id,
    media_kind: "photo",
    primary_asset: {
      asset_id: id,
      type: "PHOTO",
      original_filename: `${id}.jpg`,
      width: 300,
      height: 200,
    },
  },
});

describe("PhotoPickerDialog", () => {
  it("is a dialog around the wall that hands back the one chosen asset", async () => {
    let filter: unknown;
    worker.use(
      http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })),
      http.get("*/api/v1/assets/:id/thumbnail", () => new HttpResponse(null, { status: 204 })),
      http.post("*/api/v1/assets/list", async ({ request }) => {
        filter = ((await request.json()) as { filter?: unknown }).filter;
        return HttpResponse.json({
          items: ["a", "b"].map(item),
          total_visible: 2,
          limit: 50,
          offset: 0,
        });
      }),
    );
    const onSelect = vi.fn();
    const screen = await renderWithProviders(
      <WorkerProvider>
        <PhotoPickerDialog
          open
          onOpenChange={vi.fn()}
          title="Pick an avatar"
          scopeId="picker-spec"
          onSelect={onSelect}
        />
      </WorkerProvider>,
      { router: false },
    );

    const dialog = screen.getByRole("dialog", { name: "Pick an avatar" });
    await expect.element(dialog).toBeVisible();
    await dialog.getByRole("button", { name: /b\.jpg/ }).click();

    await vi.waitFor(() => expect(onSelect).toHaveBeenCalledWith("b"));
    // The picker is locked to photographs.
    expect(filter).toMatchObject({ type: "PHOTO" });
  });
});
