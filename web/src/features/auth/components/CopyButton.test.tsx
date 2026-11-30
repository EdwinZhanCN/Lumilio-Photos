import { afterEach, describe, expect, it, vi } from "vite-plus/test";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { CopyButton } from "./CopyButton";

describe("CopyButton", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("shows success only after text was copied", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText },
    });
    const screen = await renderWithProviders(<CopyButton text="secret" />);

    await screen.getByRole("button", { name: t("common.copy") }).click();

    await expect
      .element(screen.getByRole("button", { name: t("common.copied") }))
      .toBeInTheDocument();
    expect(writeText).toHaveBeenCalledWith("secret");
  });

  it("reports failure when both clipboard mechanisms are unavailable", async () => {
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: undefined,
    });
    Object.defineProperty(document, "execCommand", {
      configurable: true,
      value: vi.fn(() => false),
    });
    const screen = await renderWithProviders(<CopyButton text="secret" />);

    await screen.getByRole("button", { name: t("common.copy") }).click();

    await expect
      .element(screen.getByRole("button", { name: t("common.copyFailed") }))
      .toBeInTheDocument();
  });
});
