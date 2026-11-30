import "@/styles/App.css";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it, vi } from "vite-plus/test";
import { userEvent } from "vite-plus/test/browser";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";

// The gallery is Playwright territory; this spec owns the page around it.
vi.mock("@/features/assets", () => ({
  AssetBrowserScope: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  AssetBrowser: () => <p>Gallery</p>,
}));

const { default: PersonDetails } = await import("./PersonDetailsFlow");

function renderPerson() {
  return renderWithProviders(
    <MemoryRouter initialEntries={["/people/4"]}>
      <Routes>
        <Route path="/people/:personId" element={<PersonDetails />} />
      </Routes>
    </MemoryRouter>,
    { router: false },
  );
}

function servePerson(person: object) {
  worker.use(
    http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })),
    http.get("*/api/v1/people/:id", () => HttpResponse.json(person)),
    http.get("*/api/v1/people/:id/cover", () => new HttpResponse(null, { status: 204 })),
    http.get("*/api/v1/people/:id/faces", () =>
      HttpResponse.json({
        total: 2,
        faces: [
          { face_id: 11, has_crop: false, is_representative: true },
          { face_id: 12, has_crop: false },
        ],
      }),
    ),
  );
}

describe("Person detail", () => {
  it("opens with the name, the count and the gallery", async () => {
    servePerson({ person_id: 4, name: "Ada", asset_count: 31, member_count: 40 });

    const screen = await renderPerson();

    await expect.element(screen.getByRole("heading", { level: 1 }).getByText("Ada")).toBeVisible();
    await expect.element(screen.getByText("31")).toBeVisible();
    await expect.element(screen.getByText("Gallery")).toBeVisible();
  });

  it("renames in place, saving the trimmed name", async () => {
    let body: unknown;
    servePerson({ person_id: 4, name: "Ada", asset_count: 31 });
    worker.use(
      http.patch("*/api/v1/people/:id", async ({ request }) => {
        body = await request.json();
        return HttpResponse.json({});
      }),
    );

    const screen = await renderPerson();
    await screen.getByRole("button", { name: t("people.details.nameLabel") }).click();
    const field = screen.getByRole("textbox", { name: t("people.details.nameLabel") });
    await userEvent.fill(field, "  Ada L  ");
    await userEvent.keyboard("{Enter}");

    await vi.waitFor(() => expect(body).toEqual({ name: "Ada L" }));
  });

  it("reviews faces in a dialog where choosing a face enables the corrections", async () => {
    servePerson({ person_id: 4, name: "Ada", asset_count: 31 });

    const screen = await renderPerson();
    await screen.getByRole("button", { name: t("people.details.reviewFaces") }).click();

    const dialog = screen.getByRole("dialog", { name: t("people.faces.title") });
    await expect.element(dialog).toBeVisible();
    const move = dialog.getByRole("button", { name: t("people.faces.move") });
    await expect.element(move).toBeDisabled();
    await dialog.getByRole("button", { name: /12/ }).click();
    await expect.element(move).toBeEnabled();
    await expect
      .element(dialog.getByRole("button", { name: t("people.faces.setCover") }))
      .toBeEnabled();
  });

  it("shows the failure with a retry path", async () => {
    worker.use(
      http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })),
      http.get("*/api/v1/people/:id", () =>
        HttpResponse.json({ title: "Failed" }, { status: 500 }),
      ),
    );

    const screen = await renderPerson();

    await expect.element(screen.getByText(t("people.details.loadError"))).toBeVisible();
    await expect.element(screen.getByRole("button", { name: t("common.retry") })).toBeVisible();
  });
});
