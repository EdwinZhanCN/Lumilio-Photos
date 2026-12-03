import "@/styles/App.css";
import { describe, expect, it, vi } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { AlbumFormModal } from "./AlbumFormModal";
import { albumFixture } from "@test/assets";

const album = albumFixture({
  album_id: 4,
  album_name: "Summer Trip",
  description: "Two weeks by the sea",
  cover_asset_id: "cover-1",
});

function serveThumbnails() {
  worker.use(
    http.get("*/api/v1/assets/:id/thumbnail", () => new HttpResponse(null, { status: 204 })),
  );
}

describe("AlbumFormModal", () => {
  it("seeds the form from the album being edited", async () => {
    serveThumbnails();
    await renderWithProviders(<AlbumFormModal open mode="edit" album={album} onClose={() => {}} />);

    await expect
      .element(page.getByLabelText(t("collections.createModal.fields.name.label")))
      .toHaveValue("Summer Trip");
    await expect
      .element(
        page.getByRole("textbox", {
          name: t("collections.createModal.fields.description.label"),
        }),
      )
      .toHaveValue("Two weeks by the sea");
  });

  it("keeps a new album from being created without a cover", async () => {
    await renderWithProviders(<AlbumFormModal open mode="create" onClose={() => {}} />);

    await page.getByLabelText(t("collections.createModal.fields.name.label")).fill("Autumn");

    await expect
      .element(page.getByRole("button", { name: t("collections.createModal.actions.create") }))
      .toBeDisabled();
  });

  it("shows a failed save inside the dialog and stays open", async () => {
    serveThumbnails();
    const onClose = vi.fn();
    worker.use(
      http.put("*/api/v1/albums/4", () => HttpResponse.json({ title: "Failed" }, { status: 500 })),
    );

    await renderWithProviders(<AlbumFormModal open mode="edit" album={album} onClose={onClose} />);
    await page.getByRole("button", { name: t("collections.albumForm.save") }).click();

    await expect
      .element(page.getByRole("alert"))
      .toHaveTextContent(t("collections.albumForm.saveError"));
    expect(onClose).not.toHaveBeenCalled();
  });
});
