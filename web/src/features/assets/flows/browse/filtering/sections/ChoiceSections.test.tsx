import { describe, expect, it, vi } from "vite-plus/test";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { LikeSection, RatingSection, TypeSection } from "./ChoiceSections";

describe("ChoiceSections", () => {
  it("chooses a like state", async () => {
    const onValueChange = vi.fn();
    const screen = await renderWithProviders(
      <LikeSection locked={false} value={undefined} onValueChange={onValueChange} />,
      { router: false },
    );

    await screen.getByRole("radio", { name: t("assets.filterTool.likeSection.liked") }).click();
    expect(onValueChange).toHaveBeenLastCalledWith(true);
  });

  it("returns to All through the first option", async () => {
    const onValueChange = vi.fn();
    const screen = await renderWithProviders(
      <LikeSection locked={false} value onValueChange={onValueChange} />,
      { router: false },
    );

    await screen.getByRole("radio", { name: t("assets.filterTool.common.all") }).click();
    expect(onValueChange).toHaveBeenLastCalledWith(undefined);
  });

  it("offers no change while the field is locked by the view", async () => {
    const screen = await renderWithProviders(<LikeSection locked value onValueChange={vi.fn()} />, {
      router: false,
    });

    await expect
      .element(screen.getByRole("radio", { name: t("assets.filterTool.likeSection.unliked") }))
      .toBeDisabled();
    await expect
      .element(screen.getByText(t("assets.filterTool.sectionShell.locked")))
      .toBeVisible();
  });

  it("picks a rating from a select", async () => {
    const onValueChange = vi.fn();
    const screen = await renderWithProviders(
      <RatingSection locked={false} value={undefined} onValueChange={onValueChange} />,
      { router: false },
    );

    await screen
      .getByRole("combobox", { name: t("assets.filterTool.ratingSection.title") })
      .click();
    await screen
      .getByRole("option", { name: t("assets.filterTool.ratingSection.rating_n", { n: 4 }) })
      .click();

    expect(onValueChange).toHaveBeenCalledWith(4);
  });

  it("picks a media type including Audio from a select", async () => {
    const onValueChange = vi.fn();
    const screen = await renderWithProviders(
      <TypeSection locked={false} value={undefined} onValueChange={onValueChange} />,
      { router: false },
    );

    await screen.getByRole("combobox", { name: t("assets.filterTool.typeSection.title") }).click();
    await screen.getByRole("option", { name: t("assets.typeSwitch.audio") }).click();

    expect(onValueChange).toHaveBeenCalledWith("AUDIO");
  });
});
