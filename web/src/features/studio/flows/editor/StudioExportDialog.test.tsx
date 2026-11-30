import { useState } from "react";
import { describe, expect, it, vi } from "vite-plus/test";
import { userEvent } from "vite-plus/test/browser";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import {
  defaultPhotoExportSettings,
  type PhotoExportArtifact,
  type PhotoExportSettings,
} from "@/lib/photo-export/model";
import { StudioExportDialog } from "./StudioExportDialog";
import "@/styles/App.css";

function Harness({
  onExport,
  onClose,
}: {
  onExport: (settings: PhotoExportSettings, signal: AbortSignal) => Promise<PhotoExportArtifact>;
  onClose: () => void;
}) {
  const [settings, setSettings] = useState(() => defaultPhotoExportSettings("harbour.jpg"));
  return (
    <StudioExportDialog
      open
      settings={settings}
      onChange={setSettings}
      sourceWidth={6000}
      sourceHeight={4000}
      onExport={onExport}
      onNotice={() => {}}
      onClose={onClose}
    />
  );
}

describe("Studio export dialog", () => {
  it("shows the output size before anything is exported", async () => {
    const screen = await renderWithProviders(<Harness onExport={vi.fn()} onClose={vi.fn()} />);
    await expect.element(screen.getByText("6000 × 4000")).toBeVisible();
  });

  it("cannot be dismissed while an export is pending", async () => {
    let finish: (artifact: PhotoExportArtifact) => void = () => {};
    const pending = new Promise<PhotoExportArtifact>((resolve) => {
      finish = resolve;
    });
    const close = vi.fn();
    const screen = await renderWithProviders(<Harness onExport={() => pending} onClose={close} />);

    await screen.getByRole("button", { name: t("photoExport.confirm"), exact: true }).click();
    await expect
      .element(screen.getByRole("button", { name: t("photoExport.exporting"), exact: true }))
      .toHaveAttribute("aria-busy", "true");

    await userEvent.keyboard("{Escape}");
    expect(close).not.toHaveBeenCalled();
    await expect.element(screen.getByRole("dialog")).toBeVisible();

    // Settle the export so the dialog is released.
    finish({ blob: new Blob(["x"], { type: "image/jpeg" }) });
    await expect.poll(() => close.mock.calls.length).toBe(1);
  });

  it("shows a failure inside the dialog and keeps the settings", async () => {
    const close = vi.fn();
    const screen = await renderWithProviders(
      <Harness onExport={() => Promise.reject(new Error("fixture failure"))} onClose={close} />,
    );
    await screen.getByRole("button", { name: t("photoExport.confirm"), exact: true }).click();

    const alert = screen.getByRole("dialog").getByRole("alert");
    await expect.element(alert).toBeVisible();
    await expect
      .element(screen.getByRole("button", { name: t("photoExport.confirm"), exact: true }))
      .toBeEnabled();
    expect(close).not.toHaveBeenCalled();
  });
});
