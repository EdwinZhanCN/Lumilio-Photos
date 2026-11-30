import "@/styles/App.css";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it } from "vite-plus/test";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import Edited from "./EditedFlow";

// The list Studio keeps in this browser.
const KEY = "lumilio.studio.recent_edits.v1";

function renderEdited() {
  return renderWithProviders(
    <MemoryRouter initialEntries={["/collections/utilities/edited"]}>
      <Routes>
        <Route path="/collections/utilities/edited" element={<Edited />} />
      </Routes>
    </MemoryRouter>,
    { router: false },
  );
}

describe("Edited", () => {
  beforeEach(() => localStorage.removeItem(KEY));
  afterEach(() => localStorage.removeItem(KEY));

  it("says nothing has been edited and offers no way to clear", async () => {
    const screen = await renderEdited();

    await expect
      .element(screen.getByRole("heading", { name: t("collections.utilities.edited.title") }))
      .toBeVisible();
    await expect.element(screen.getByText(t("collections.edited.facts"))).toBeVisible();
    await expect.element(screen.getByText(t("collections.edited.emptyTitle"))).toBeVisible();
    await expect
      .element(screen.getByRole("button", { name: t("collections.edited.clear") }))
      .not.toBeInTheDocument();
  });

  it("lists past edits as tiles that open Studio, and clears the list after confirming", async () => {
    localStorage.setItem(
      KEY,
      JSON.stringify([
        {
          assetId: "a1",
          name: "harbour.jpg",
          width: 3,
          height: 2,
          editedAt: new Date().toISOString(),
        },
        {
          assetId: "a2",
          name: "market.jpg",
          width: 3,
          height: 2,
          editedAt: new Date(Date.now() - 86_400_000).toISOString(),
        },
      ]),
    );
    const screen = await renderEdited();

    await expect
      .element(screen.getByRole("link", { name: "harbour.jpg" }))
      .toHaveAttribute("href", "/studio?assetId=a1");
    await expect
      .element(screen.getByRole("link", { name: "market.jpg" }))
      .toHaveAttribute("href", "/studio?assetId=a2");

    await screen.getByRole("button", { name: t("collections.edited.clear") }).click();
    const dialog = screen.getByRole("alertdialog");
    await dialog.getByRole("button", { name: t("collections.edited.clearConfirm") }).click();

    await expect.element(screen.getByText(t("collections.edited.emptyTitle"))).toBeVisible();
    expect(localStorage.getItem(KEY)).toBeNull();
  });
});
