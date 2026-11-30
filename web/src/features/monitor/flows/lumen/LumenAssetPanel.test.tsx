import "@/styles/App.css";
import { describe, expect, it, vi } from "vite-plus/test";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { generateFixture } from "./fixture/generateFixture";
import { LumenAssetPanel } from "./LumenPanel";

describe("LumenAssetPanel", () => {
  const fixture = generateFixture();
  const portrait = fixture.placed.find((asset) => fixture.details.get(asset.id)!.faces > 0)!;
  const detail = fixture.details.get(portrait.id)!;
  const beside = fixture.neighbours
    .get(portrait.id)!
    .map((id) => fixture.placed.find((asset) => asset.id === id))
    .filter((asset) => asset !== undefined);

  it("shows what Lumen found, the five beside it, and a way back", async () => {
    const onBack = vi.fn();
    const onOpen = vi.fn();
    const names = new Map(beside.map((asset) => [asset.id, fixture.details.get(asset.id)!.name]));
    const screen = await renderWithProviders(
      <LumenAssetPanel
        asset={portrait}
        detail={detail}
        subject="Portraits"
        neighbours={beside}
        neighbourNames={names}
        onBack={onBack}
        onOpen={onOpen}
      />,
    );
    await expect.element(screen.getByRole("img", { name: detail.name })).toBeVisible();
    await expect.element(screen.getByText("Portraits")).toBeVisible();
    await expect.element(screen.getByText(String(detail.faces), { exact: true })).toBeVisible();
    // Nothing found is a dash, not a zero.
    await expect.element(screen.getByText("—").first()).toBeVisible();

    const first = beside[0];
    await screen.getByRole("button", { name: names.get(first.id)! }).click();
    expect(onOpen).toHaveBeenCalledWith(first.id);
    await screen.getByRole("button", { name: t("monitor.lumen.asset.back") }).click();
    expect(onBack).toHaveBeenCalledOnce();
  });

  it("says so when the Server has nothing about the asset", async () => {
    const screen = await renderWithProviders(
      <LumenAssetPanel
        asset={portrait}
        detail={null}
        subject={null}
        neighbours={[]}
        neighbourNames={new Map()}
        onBack={() => {}}
        onOpen={() => {}}
      />,
    );
    await expect.element(screen.getByText(t("monitor.lumen.asset.noDetail"))).toBeVisible();
  });
});
