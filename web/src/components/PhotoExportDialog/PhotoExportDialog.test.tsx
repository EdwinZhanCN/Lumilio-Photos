import { useState } from "react";
import { describe, expect, it, vi } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import {
  defaultPhotoExportSettings,
  type PhotoExportArtifact,
  type PhotoExportSettings,
} from "@/lib/photo-export/model";
import { PhotoExportDialog } from "./PhotoExportDialog";
import "@/styles/App.css";

function Harness({
  onExport,
  onClose = () => {},
}: {
  onExport: (settings: PhotoExportSettings, signal: AbortSignal) => Promise<PhotoExportArtifact>;
  onClose?: () => void;
}) {
  const [settings, setSettings] = useState(() => defaultPhotoExportSettings("travel.jpg"));
  return (
    <PhotoExportDialog
      open
      settings={settings}
      onChange={setSettings}
      formats={["jpeg", "png", "webp"]}
      sourceWidth={960}
      sourceHeight={1360}
      sourceLabel={t("photoExport.studioSource")}
      metadataNote={t("photoExport.studioMetadata")}
      onExport={onExport}
      onClose={onClose}
      onNotice={() => {}}
    />
  );
}

describe("shared photo export dialog", () => {
  it("locks settings and duplicate submission until the current export settles", async () => {
    let rejectExport: (reason: Error) => void = () => {};
    const pending = new Promise<PhotoExportArtifact>((_resolve, reject) => {
      rejectExport = reject;
    });
    const exportImage = vi.fn(() => pending);
    const screen = await renderWithProviders(<Harness onExport={exportImage} />);
    await screen.getByRole("button", { name: t("photoExport.confirm"), exact: true }).click();
    await expect
      .element(screen.getByRole("button", { name: t("photoExport.exporting"), exact: true }))
      .toHaveAttribute("aria-busy", "true");
    await expect
      .element(screen.getByLabelText(t("photoExport.filename"), { exact: true }))
      .toBeDisabled();
    expect(exportImage).toHaveBeenCalledTimes(1);
    rejectExport(new Error("fixture failure"));
    await expect.element(screen.getByRole("alert")).toBeVisible();
    await expect
      .element(screen.getByLabelText(t("photoExport.filename"), { exact: true }))
      .toBeEnabled();
  });
  it("offers only supported formats and Escape closes without starting an export", async () => {
    const exportImage = vi.fn();
    const close = vi.fn();
    const screen = await renderWithProviders(<Harness onExport={exportImage} onClose={close} />);
    await screen.getByRole("combobox", { name: t("photoExport.format"), exact: true }).click();
    const options = screen.getByRole("option");
    await expect.element(options.first()).toBeVisible();
    expect(options.elements().map((option) => option.textContent)).toEqual(["JPEG", "PNG", "WEBP"]);
    await userEvent.keyboard("{Escape}");
    await userEvent.keyboard("{Escape}");
    await expect.poll(() => close.mock.calls.length).toBe(1);
    expect(exportImage).not.toHaveBeenCalled();
  });
  it("aborts delivery when its owner unmounts during an export", async () => {
    let finish: (artifact: PhotoExportArtifact) => void = () => {};
    const pending = new Promise<PhotoExportArtifact>((resolve) => {
      finish = resolve;
    });
    const signals: AbortSignal[] = [];
    const downloads: string[] = [];
    const listen = (event: MouseEvent) => {
      if (event.target instanceof HTMLAnchorElement && event.target.download) {
        event.preventDefault();
        downloads.push(event.target.download);
      }
    };
    document.addEventListener("click", listen);
    try {
      const screen = await renderWithProviders(
        <Harness
          onExport={(_settings, signal) => {
            signals.push(signal);
            return pending;
          }}
        />,
      );
      await screen.getByRole("button", { name: t("photoExport.confirm"), exact: true }).click();
      await screen.unmount();
      expect(signals[0].aborted).toBe(true);
      finish({ blob: new Blob(["fixture"], { type: "image/jpeg" }) });
      await pending;
      expect(downloads).toEqual([]);
    } finally {
      document.removeEventListener("click", listen);
    }
  });
  it("fits its controls at mobile and desktop widths", async () => {
    const screen = await renderWithProviders(<Harness onExport={vi.fn()} />);
    for (const width of [390, 1280]) {
      await page.viewport(width, 900);
      const dialog = screen.getByRole("dialog", { name: t("photoExport.title") });
      await expect.element(dialog).toBeVisible();
      expect(dialog.element().scrollWidth).toBeLessThanOrEqual(dialog.element().clientWidth + 1);
      const confirm = screen.getByRole("button", { name: t("photoExport.confirm"), exact: true });
      await expect.element(confirm).toBeVisible();
      // The primary action stays inside the viewport at this width.
      const box = confirm.element().getBoundingClientRect();
      expect(box.left).toBeGreaterThanOrEqual(0);
      expect(box.right).toBeLessThanOrEqual(width);
    }
  });
});
