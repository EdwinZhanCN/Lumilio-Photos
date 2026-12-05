import "@/styles/App.css";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import Folders from "./FoldersFlow";

function renderFolders() {
  worker.use(http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })));
  return renderWithProviders(
    <MemoryRouter initialEntries={["/collections/folders"]}>
      <Routes>
        <Route path="/collections/folders" element={<Folders />} />
        <Route path="/collections/folders/:folderKey" element={<p>Folder opened</p>} />
      </Routes>
    </MemoryRouter>,
    { router: false },
  );
}

const root = (path: string) =>
  http.get("*/api/v1/assets/folders", ({ request }) => {
    const parent = new URL(request.url).searchParams.get("path") ?? "";
    if (parent === "") {
      return HttpResponse.json({
        folders: [
          {
            repository_id: "r1",
            repository_name: "Family",
            folder_path: path,
            display_name: path,
            asset_count: 24,
          },
        ],
      });
    }
    return HttpResponse.json({
      folders: [
        {
          repository_id: "r1",
          repository_name: "Family",
          folder_path: `${path}/06`,
          display_name: "06",
          asset_count: 9,
        },
      ],
    });
  });

describe("Folders index", () => {
  it("groups folders by Repository with their path and count", async () => {
    worker.use(root("2025"));

    const screen = await renderFolders();

    await expect.element(screen.getByRole("heading", { name: "Family" })).toBeVisible();
    await expect.element(screen.getByRole("link", { name: "2025" })).toBeVisible();
    await expect.element(screen.getByText("24")).toBeVisible();
  });

  it("loads subfolders only when a row is opened", async () => {
    worker.use(root("2025"));

    const screen = await renderFolders();
    await screen
      .getByRole("button", { name: t("collections.folders.showSubfolders", { name: "2025" }) })
      .click();

    await expect.element(screen.getByRole("link", { name: "06" })).toBeVisible();
  });

  it("says so when no Repository has folders", async () => {
    worker.use(http.get("*/api/v1/assets/folders", () => HttpResponse.json({ folders: [] })));

    const screen = await renderFolders();

    await expect.element(screen.getByText(t("collections.emptyFolders"))).toBeVisible();
  });

  it("shows the failure with a retry", async () => {
    worker.use(
      http.get("*/api/v1/assets/folders", () =>
        HttpResponse.json({ title: "Failed" }, { status: 500 }),
      ),
    );

    const screen = await renderFolders();

    await expect.element(screen.getByText(t("collections.folders.loadError"))).toBeVisible();
    await expect.element(screen.getByRole("button", { name: t("common.retry") })).toBeVisible();
  });
});
