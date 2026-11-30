import { afterEach, describe, expect, it, vi } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import type { Asset } from "@/lib/assets/types";
import AssetViewer from "./AssetViewer";

// A 1x1 PNG, so the viewer's <img> really loads and reports its final place.
const PNG = Uint8Array.from(
  atob(
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==",
  ),
  (c) => c.charCodeAt(0),
);

const first = {
  asset_id: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
  type: "PHOTO",
  original_filename: "first.jpg",
  taken_time: "2025-10-18T14:32:07Z",
  width: 3,
  height: 2,
} satisfies Asset;
const second = {
  ...first,
  asset_id: "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb",
  original_filename: "second.jpg",
};

function serveViewer() {
  worker.use(
    http.get("*/api/v1/assets/:id/availability", () => HttpResponse.json({ message: "available" })),
    http.get("*/api/v1/assets/:id/media-item", ({ params }) =>
      HttpResponse.json({
        asset_id: params.id,
        media_item: { media_kind: "photo", primary_asset_id: params.id, components: [] },
      }),
    ),
    http.get(
      "*/api/v1/assets/:id/thumbnail",
      () => new HttpResponse(PNG, { headers: { "Content-Type": "image/png" } }),
    ),
    http.get("*/api/v1/assets/:id/tags", () => HttpResponse.json({ tags: [] })),
    http.get("*/api/v1/assets/:id", ({ params }) => HttpResponse.json({ asset_id: params.id })),
    http.get("*/api/v1/albums*", () => HttpResponse.json({ albums: [] })),
    http.get("*/api/v1/share-links", () => HttpResponse.json({ items: [] })),
  );
}

const tiles: HTMLElement[] = [];
function addTile(assetId: string) {
  const tile = document.createElement("div");
  tile.dataset.assetId = assetId;
  Object.assign(tile.style, {
    position: "fixed",
    left: "20px",
    top: "300px",
    width: "120px",
    height: "80px",
  });
  document.body.appendChild(tile);
  tiles.push(tile);
  return tile;
}

/** Keyframe animations started through the Web Animations API, by what they move. */
function spyAnimate() {
  return vi.spyOn(Element.prototype, "animate");
}
const moves = (spy: ReturnType<typeof spyAnimate>) =>
  spy.mock.calls.filter(([frames]) => (frames as Keyframe[]).some((frame) => "transform" in frame));
const fades = (spy: ReturnType<typeof spyAnimate>) =>
  spy.mock.calls.filter(([frames]) => (frames as Keyframe[]).every((frame) => "opacity" in frame));

afterEach(() => {
  vi.restoreAllMocks();
  tiles.splice(0).forEach((tile) => tile.remove());
});

describe("Into an asset and back", () => {
  it("grows the thumbnail to the image once, and returns it to its tile once on closing", async () => {
    serveViewer();
    const tile = addTile(first.asset_id);
    const spy = spyAnimate();
    const onClose = vi.fn();
    const screen = await renderWithProviders(
      <AssetViewer
        photos={[first, second]}
        initialSlide={0}
        onClose={onClose}
        onNavigate={vi.fn()}
        prefersReducedMotion={false}
      />,
    );
    await expect.element(screen.getByRole("img", { name: "first.jpg" })).toBeVisible();
    // The viewer takes the keyboard focus as it opens.
    expect(document.activeElement).toBe(
      screen.getByRole("region", { name: t("assets.viewer.label") }).element(),
    );

    await expect.poll(() => moves(spy).length).toBe(1);
    const [frames, options] = moves(spy)[0]!;
    const from = (frames as Keyframe[])[0]!.transform as string;
    expect(from).toContain("translate");
    expect(from).toContain("scale");
    expect((frames as Keyframe[])[1]!.transform).toBe("none");
    expect((options as KeyframeAnimationOptions).duration).toBe(240);
    expect(fades(spy).length).toBe(1);
    // The tile is hidden while its picture is in the air.
    expect(tile.style.visibility).toBe("hidden");
    await expect.poll(() => tile.style.visibility).toBe("");

    // Nothing else moves while the viewer stays open, and navigation does not replay it.
    await screen.getByRole("button", { name: t("common.next") }).click({ force: true });
    expect(moves(spy).length).toBe(1);

    await screen
      .getByRole("button", { name: t("common.close"), exact: true })
      .first()
      .click();
    await screen
      .getByRole("button", { name: t("common.close"), exact: true })
      .first()
      .click();
    await expect.poll(() => onClose.mock.calls.length).toBe(1);
    expect(moves(spy).length).toBe(2);
    const closing = (moves(spy)[1]![0] as Keyframe[])[0]!.transform;
    expect(closing).toBe("none");
    expect(tile.style.visibility).toBe("");
  });

  it("is an opacity change under reduced motion", async () => {
    serveViewer();
    addTile(first.asset_id);
    const spy = spyAnimate();
    const onClose = vi.fn();
    const screen = await renderWithProviders(
      <AssetViewer
        photos={[first]}
        initialSlide={0}
        onClose={onClose}
        onNavigate={vi.fn()}
        prefersReducedMotion
      />,
    );
    await expect.element(screen.getByRole("img", { name: "first.jpg" })).toBeVisible();
    await screen
      .getByRole("button", { name: t("common.close"), exact: true })
      .first()
      .click();
    await expect.poll(() => onClose.mock.calls.length).toBe(1);
    expect(moves(spy)).toHaveLength(0);
    expect(fades(spy)).toHaveLength(2);
  });

  it("only fades when there is no tile, as when opened by a direct URL", async () => {
    serveViewer();
    const spy = spyAnimate();
    const screen = await renderWithProviders(
      <AssetViewer
        photos={[first]}
        initialSlide={0}
        onClose={vi.fn()}
        onNavigate={vi.fn()}
        prefersReducedMotion={false}
      />,
    );
    await expect.element(screen.getByRole("img", { name: "first.jpg" })).toBeVisible();
    expect(moves(spy)).toHaveLength(0);
    expect(fades(spy)).toHaveLength(1);
  });
});

describe("viewer bar", () => {
  it("names the asset by its date and places it within a stack", async () => {
    serveViewer();
    const screen = await renderWithProviders(
      <AssetViewer
        photos={[first, second]}
        initialSlide={1}
        stack
        onClose={vi.fn()}
        onNavigate={vi.fn()}
        prefersReducedMotion
      />,
    );
    await expect
      .element(screen.getByText(t("assets.viewer.position", { index: "2", total: "2" })))
      .toBeVisible();
    await expect
      .element(screen.getByRole("navigation", { name: t("assets.viewer.filmstrip") }))
      .toBeVisible();
  });

  it("shows no position when it is not known", async () => {
    serveViewer();
    const screen = await renderWithProviders(
      <AssetViewer
        photos={[first, second]}
        initialSlide={0}
        onClose={vi.fn()}
        onNavigate={vi.fn()}
        prefersReducedMotion
      />,
    );
    await expect
      .element(screen.getByText(t("assets.viewer.position", { index: "1", total: "2" })))
      .not.toBeInTheDocument();
    await expect
      .element(screen.getByRole("navigation", { name: t("assets.viewer.filmstrip") }))
      .not.toBeInTheDocument();
  });

  it("opens the info panel beside the picture on a wide screen", async () => {
    await page.viewport(1280, 800);
    serveViewer();
    const screen = await renderWithProviders(
      <AssetViewer
        photos={[first]}
        initialSlide={0}
        onClose={vi.fn()}
        onNavigate={vi.fn()}
        prefersReducedMotion
      />,
    );
    await screen.getByRole("button", { name: t("assets.mediaViewer.toggleInfo") }).click();
    const panel = screen.getByRole("complementary");
    await expect.element(panel).toBeVisible();
    await expect.element(panel.getByText("first.jpg", { exact: true })).toBeVisible();
    // It pushes the picture: the image ends where the panel begins.
    const image = screen.getByRole("img", { name: "first.jpg" }).element().getBoundingClientRect();
    expect(image.right).toBeLessThanOrEqual(panel.element().getBoundingClientRect().left + 1);
  });

  it("opens the info panel as a drawer on a narrow screen", async () => {
    await page.viewport(390, 800);
    serveViewer();
    const screen = await renderWithProviders(
      <AssetViewer
        photos={[first]}
        initialSlide={0}
        onClose={vi.fn()}
        onNavigate={vi.fn()}
        prefersReducedMotion
      />,
    );
    await screen.getByRole("button", { name: t("assets.mediaViewer.toggleInfo") }).click();
    await expect
      .element(screen.getByRole("dialog", { name: t("assets.viewer.info") }))
      .toBeVisible();
  });
});

describe("moving to the Trash from the viewer", () => {
  it("previews the impact, confirms with the object named, and shows a failure inside the dialog", async () => {
    await page.viewport(1280, 800);
    serveViewer();
    worker.use(
      http.post("*/api/v1/assets/delete-impact", () =>
        HttpResponse.json({
          assets: 1,
          files: 1,
          bytes: 1024,
          repositories: [],
          retention_days: 30,
        }),
      ),
      http.delete("*/api/v1/assets/:id", () =>
        HttpResponse.json({ message: "fixture failure" }, { status: 500 }),
      ),
    );
    const screen = await renderWithProviders(
      <AssetViewer
        photos={[first]}
        initialSlide={0}
        onClose={vi.fn()}
        onNavigate={vi.fn()}
        prefersReducedMotion
      />,
    );
    await screen.getByRole("button", { name: t("assets.assetsPageHeader.moreActions") }).click();
    await screen.getByRole("menuitem", { name: t("delete.confirm"), exact: true }).click();
    const dialog = screen.getByRole("dialog", { name: t("delete.confirmTitle") });
    await expect.element(dialog).toBeVisible();
    const confirm = dialog.getByRole("button", { name: t("delete.confirm"), exact: true });
    await expect.element(confirm).toBeEnabled();
    await confirm.click();
    await expect.element(dialog.getByRole("alert")).toBeVisible();
    await expect.element(dialog).toBeVisible();
  });
});
