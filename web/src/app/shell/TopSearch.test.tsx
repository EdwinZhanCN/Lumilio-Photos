import { useLocation } from "react-router-dom";
import { describe, expect, it } from "vite-plus/test";
import { userEvent } from "vitest/browser";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import TopSearch from "./TopSearch";

function Where() {
  const { pathname, search } = useLocation();
  return <output data-testid="where">{pathname + search}</output>;
}

describe("TopSearch", () => {
  it("opens Assets with the query in the URL", async () => {
    const screen = await renderWithProviders(
      <>
        <TopSearch narrow={false} />
        <Where />
      </>,
      { route: "/collections/albums" },
    );

    await screen.getByRole("searchbox", { name: t("shell.search.assets") }).fill("red door");
    await userEvent.keyboard("{Enter}");
    await expect.element(screen.getByTestId("where")).toHaveTextContent("/?q=red+door");
  });

  it("searches music while inside Music", async () => {
    const screen = await renderWithProviders(
      <>
        <TopSearch narrow={false} />
        <Where />
      </>,
      { route: "/music?view=albums" },
    );

    await screen.getByRole("searchbox", { name: t("shell.search.music") }).fill("jazz");
    await userEvent.keyboard("{Enter}");
    await expect
      .element(screen.getByTestId("where"))
      .toHaveTextContent("/music?view=albums&q=jazz");
  });

  it("focuses the field on Ctrl+K", async () => {
    const screen = await renderWithProviders(<TopSearch narrow={false} />);

    await userEvent.keyboard("{Control>}k{/Control}");
    await expect
      .element(screen.getByRole("searchbox", { name: t("shell.search.assets") }))
      .toHaveFocus();
  });

  it("collapses to a button below 1024 px and expands on press", async () => {
    const screen = await renderWithProviders(<TopSearch narrow />);

    expect(screen.getByRole("searchbox").elements()).toEqual([]);
    await screen.getByRole("button", { name: t("shell.search.assets") }).click();
    await expect.element(screen.getByRole("searchbox")).toHaveFocus();
  });
});
