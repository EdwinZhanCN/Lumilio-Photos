import { describe, expect, it } from "vite-plus/test";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import AppearanceSection from "./AppearanceSection";

describe("AppearanceSection", () => {
  it("has exactly three rows: theme, language, and region", async () => {
    const screen = await renderWithProviders(<AppearanceSection />);

    await expect
      .element(screen.getByRole("heading", { name: t("settings.nav.appearance"), level: 1 }))
      .toBeVisible();
    expect(screen.getByRole("listitem").elements()).toHaveLength(3);
    await expect
      .element(
        screen.getByRole("radiogroup", { name: t("settings.appearanceSettings.theme.label") }),
      )
      .toBeVisible();
    await expect
      .element(screen.getByRole("radiogroup", { name: t("settings.language") }))
      .toBeVisible();
    await expect
      .element(screen.getByRole("combobox", { name: t("settings.region") }))
      .toBeVisible();
  });

  it("switches the theme at once", async () => {
    const screen = await renderWithProviders(<AppearanceSection />);

    await screen.getByRole("radio", { name: t("settings.appearanceSettings.theme.dark") }).click();

    await expect
      .element(screen.getByRole("radio", { name: t("settings.appearanceSettings.theme.dark") }))
      .toBeChecked();
  });
});
