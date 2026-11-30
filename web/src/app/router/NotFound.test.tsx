import { MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it } from "vite-plus/test";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import NotFound from "./NotFound";

describe("NotFound", () => {
  it("says one sentence and offers one way back", async () => {
    const screen = await renderWithProviders(
      <MemoryRouter initialEntries={["/missing-page"]}>
        <Routes>
          <Route path="*" element={<NotFound />} />
        </Routes>
      </MemoryRouter>,
      { router: false },
    );

    await expect.element(screen.getByRole("heading", { name: t("notFound.title") })).toBeVisible();
    await expect.element(screen.getByText(t("notFound.description"))).toBeVisible();
    await expect
      .element(screen.getByRole("link", { name: t("notFound.home") }))
      .toHaveAttribute("href", "/");
    expect(screen.getByRole("button").elements()).toEqual([]);
  });
});
