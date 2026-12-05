import { describe, expect, it } from "vite-plus/test";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { BreadcrumbProvider } from "./BreadcrumbContext";
import { useBreadcrumbs } from "./BreadcrumbContext";
import { Breadcrumbs } from "./Breadcrumbs";

function Publisher() {
  useBreadcrumbs([{ label: "Settings", to: "/settings" }, { label: "Appearance" }]);
  return null;
}

describe("Breadcrumbs", () => {
  it("shows the published trail with the current page last", async () => {
    const screen = await renderWithProviders(
      <BreadcrumbProvider>
        <Publisher />
        <Breadcrumbs />
      </BreadcrumbProvider>,
    );

    await expect
      .element(screen.getByRole("link", { name: "Settings" }))
      .toHaveAttribute("href", "/settings");
    await expect.element(screen.getByText("Appearance")).toHaveAttribute("aria-current", "page");
    expect(screen.getByRole("link", { name: "Appearance" }).elements()).toEqual([]);
  });

  it("falls back to one current item when the page published nothing", async () => {
    const screen = await renderWithProviders(
      <BreadcrumbProvider>
        <Breadcrumbs fallback={[{ label: "Assets" }]} />
      </BreadcrumbProvider>,
    );

    await expect.element(screen.getByText("Assets")).toHaveAttribute("aria-current", "page");
    await expect
      .element(screen.getByRole("navigation", { name: t("shell.breadcrumb.label") }))
      .toBeVisible();
  });

  it("renders nothing without a trail or a fallback", async () => {
    const screen = await renderWithProviders(
      <BreadcrumbProvider>
        <Breadcrumbs />
      </BreadcrumbProvider>,
    );
    expect(screen.getByRole("navigation").elements()).toEqual([]);
  });
});
