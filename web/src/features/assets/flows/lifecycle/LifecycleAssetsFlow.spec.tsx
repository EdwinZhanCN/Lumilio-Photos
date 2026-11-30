import "@/styles/App.css";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import AssetsTrash from "../trash/AssetsTrashFlow";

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
      lifecycle_state: "trashed",
    },
  },
});

function serveTrash(items: string[]) {
  const emptied: unknown[] = [];
  worker.use(
    http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })),
    http.get("*/api/v1/assets/trash-holds", () => HttpResponse.json({ asset_ids: [], count: 0 })),
    http.get("*/api/v1/assets/:id/thumbnail", () => new HttpResponse(null, { status: 204 })),
    http.post("*/api/v1/assets/list", () =>
      HttpResponse.json({
        items: items.map(item),
        total_visible: items.length,
        limit: 50,
        offset: 0,
      }),
    ),
    http.post("*/api/v1/assets/empty-trash", async ({ request }) => {
      emptied.push(await request.json());
      return HttpResponse.json({});
    }),
  );
  return emptied;
}

function renderTrash() {
  return renderWithProviders(
    <MemoryRouter initialEntries={["/collections/trash"]}>
      <Routes>
        <Route path="/collections/trash" element={<AssetsTrash />} />
      </Routes>
    </MemoryRouter>,
    { router: false },
  );
}

describe("Trash", () => {
  it("is quiet when the trash holds nothing: no Empty trash, one empty state", async () => {
    serveTrash([]);
    const screen = await renderTrash();

    await expect
      .element(screen.getByRole("heading", { name: t("assets.trash.title") }))
      .toBeVisible();
    await expect.element(screen.getByText(t("assets.trash.emptyTitle"))).toBeVisible();
    await expect
      .element(screen.getByRole("button", { name: t("assets.lifecycle.emptyTrash") }))
      .not.toBeInTheDocument();
  });

  it("states what the retention does and asks before emptying, naming the count", async () => {
    const emptied = serveTrash(["a", "b"]);
    const screen = await renderTrash();

    await expect
      .element(screen.getByText(t("assets.lifecycle.trashRetention")))
      .toBeVisible();
    await screen.getByRole("button", { name: t("assets.lifecycle.emptyTrash") }).click();

    const dialog = screen.getByRole("alertdialog");
    await expect
      .element(dialog.getByText(t("assets.lifecycle.emptyTitle", { count: 2 })))
      .toBeVisible();
    expect(emptied).toEqual([]);
    await dialog
      .getByRole("button", { name: t("assets.lifecycle.emptyConfirm", { count: 2 }) })
      .click();
    await expect.poll(() => emptied).toEqual([{ confirm: true }]);
  });
});
