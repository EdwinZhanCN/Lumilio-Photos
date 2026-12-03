import "@/styles/App.css";
import { describe, expect, it, vi } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import MediaThumbnail from "./MediaThumbnail";
import { assetFixture } from "@test/assets";

const tile = (child: React.ReactNode) => <div style={{ width: 200, height: 200 }}>{child}</div>;

describe("MediaThumbnail", () => {
  it("does not create per-tile backdrop-filter layers", async () => {
    const asset = assetFixture({
      asset_id: "selection-overlay-test",
      original_filename: "selection-overlay-test.jpg",
      type: "PHOTO",
    });

    await renderWithProviders(tile(<MediaThumbnail asset={asset} isSelectionMode />));

    const root = document.querySelector("[role='button']");
    expect(root).not.toBeNull();
    if (!root) return;

    const backdropFilteredDescendants = Array.from(root.querySelectorAll("*")).filter(
      (element) => getComputedStyle(element).backdropFilter !== "none",
    );
    expect(backdropFilteredDescendants).toHaveLength(0);
  });

  it("has square corners, no shadow, and no hover zoom", async () => {
    const asset = assetFixture({ asset_id: "a", original_filename: "a.jpg", type: "PHOTO" });
    await renderWithProviders(
      tile(<MediaThumbnail asset={asset} thumbnailUrl="/x.jpg?size=small" />),
    );

    const picture = document.querySelector("[role='button'] > div") as HTMLElement;
    const style = getComputedStyle(picture);
    expect(style.borderRadius).toBe("0px");
    expect(style.boxShadow).toBe("none");
    const image = document.querySelector("img") as HTMLElement;
    expect(image.className).not.toMatch(/scale/);
  });

  it("shows a video's duration at the bottom right and no play icon", async () => {
    const asset = assetFixture({
      asset_id: "v",
      original_filename: "clip.mp4",
      type: "VIDEO",
      duration: 83,
    });
    const screen = await renderWithProviders(
      tile(<MediaThumbnail asset={asset} thumbnailUrl="/x.jpg?size=small" />),
    );

    const duration = screen.getByText("1:23");
    await expect.element(duration).toBeVisible();
    expect(getComputedStyle(duration.element()).position).toBe("absolute");
    expect(document.querySelector("svg")).toBeNull();
  });

  it("shows an audio asset without artwork as a text tile with its title and duration", async () => {
    const asset = assetFixture({
      asset_id: "m",
      original_filename: "Light Chamber.mp3",
      type: "AUDIO",
      duration: 133,
    });
    const screen = await renderWithProviders(tile(<MediaThumbnail asset={asset} />));

    await expect.element(screen.getByText("Light Chamber")).toBeVisible();
    await expect.element(screen.getByText("2:13")).toBeVisible();
    expect(document.querySelector("svg")).toBeNull();
  });

  it("sets an audio sleeve from the track's tags: title, artist, duration and format", async () => {
    const asset = assetFixture({
      asset_id: "t",
      original_filename: "04-cloudburst.mp3",
      type: "AUDIO",
      duration: 133,
      specific_metadata: { title: "Cloudburst", artist: "Request", codec: "mp3" },
    });
    const screen = await renderWithProviders(tile(<MediaThumbnail asset={asset} />));

    await expect.element(screen.getByText("Cloudburst")).toBeVisible();
    await expect.element(screen.getByText("Request")).toBeVisible();
    await expect.element(screen.getByText("MP3")).toBeVisible();
    expect(screen.getByText("04-cloudburst").elements()).toHaveLength(0);
  });

  it("loads an audio asset's artwork and lays it over the tile, with the duration on it", async () => {
    // A 1x1 PNG stands in for embedded album art.
    const png = Uint8Array.from(
      atob(
        "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==",
      ),
      (c) => c.charCodeAt(0),
    );
    worker.use(
      http.get(
        "*/art/:id",
        () => new HttpResponse(png, { headers: { "Content-Type": "image/png" } }),
      ),
    );
    const asset = assetFixture({
      asset_id: "art",
      original_filename: "Track.flac",
      type: "AUDIO",
      duration: 154,
    });
    const screen = await renderWithProviders(
      tile(<MediaThumbnail asset={asset} thumbnailUrl="/art/art?size=small" />),
    );

    // The picture lies over the tile's own box. Placed after the text block it
    // sat below the clip, so the browser's lazy loading never fetched it.
    const image = document.querySelector("img") as HTMLImageElement;
    expect(getComputedStyle(image).position).toBe("absolute");
    await vi.waitFor(() => expect(image.complete && image.naturalWidth > 0).toBe(true));
    await expect.element(screen.getByText("2:34")).toBeVisible();
    expect(screen.getByText("Track").elements()).toHaveLength(0);
  });

  it("insets and rings a selected tile, and reports it as pressed", async () => {
    const onClick = vi.fn();
    const asset = assetFixture({ asset_id: "s", original_filename: "s.jpg", type: "PHOTO" });
    const screen = await renderWithProviders(
      tile(<MediaThumbnail asset={asset} isSelectionMode isSelected onClick={onClick} />),
    );

    const button = screen.getByRole("button", { name: /s\.jpg/ });
    await expect.element(button).toHaveAttribute("aria-pressed", "true");
    const picture = button.element().firstElementChild as HTMLElement;
    expect(picture.className).toMatch(/scale-95/);
    expect(picture.className).toMatch(/ring-accent/);
    await button.click();
    expect(onClick).toHaveBeenCalledOnce();
  });

  it("keeps looking for an arriving asset's picture without a warning mark, and shows it once it exists", async () => {
    const png = Uint8Array.from(
      atob(
        "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==",
      ),
      (c) => c.charCodeAt(0),
    );
    // The thumbnail does not exist for the first four looks (1 + 2 + 4 + 8 s
    // would spend the three retries of a finished asset), then it does.
    let looks = 0;
    worker.use(
      http.get("*/arriving/:id", () => {
        looks += 1;
        return looks <= 4
          ? new HttpResponse(null, { status: 404 })
          : new HttpResponse(png, { headers: { "Content-Type": "image/png" } });
      }),
    );
    const asset = assetFixture({
      asset_id: "arriving",
      original_filename: "arriving.jpg",
      type: "PHOTO",
      status: { state: "processing" },
    });
    const screen = await renderWithProviders(
      tile(<MediaThumbnail asset={asset} thumbnailUrl="/arriving/arriving?size=small" />),
    );

    await vi.waitFor(
      () => {
        const image = document.querySelector("img") as HTMLImageElement | null;
        expect(image?.complete && image.naturalWidth > 0).toBe(true);
      },
      { timeout: 25_000, interval: 250 },
    );
    expect(looks).toBe(5);
    expect(screen.getByText("No preview").elements()).toHaveLength(0);
  }, 30_000);

  it("keeps a neutral tile with a warning mark when the picture cannot load", async () => {
    const asset = assetFixture({
      asset_id: "f",
      original_filename: "f.jpg",
      type: "PHOTO",
      status: { state: "failed" },
    });
    const screen = await renderWithProviders(
      tile(<MediaThumbnail asset={asset} thumbnailUrl="/missing-picture.jpg?size=small" />),
    );
    // Three retries with growing delays are spent before the tile counts as failed.
    await vi.waitFor(() => expect(screen.getByText("No preview").elements().length).toBe(1), {
      timeout: 12_000,
    });
  }, 15_000);
});
