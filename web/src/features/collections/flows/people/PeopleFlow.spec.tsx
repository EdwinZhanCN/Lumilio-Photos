import "@/styles/App.css";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import PeopleFlow from "./PeopleFlow";

function capabilities(available: boolean) {
  return http.get("*/api/v1/capabilities", () =>
    HttpResponse.json({
      ml: {
        discovery_state: "healthy",
        tasks: { face_recognition: { enabled: true, available } },
      },
      llm: {},
    }),
  );
}

function serveCommon() {
  worker.use(
    http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })),
    http.get("*/api/v1/people/:id/cover", () => new HttpResponse(null, { status: 204 })),
  );
}

function renderPeople() {
  return renderWithProviders(
    <MemoryRouter initialEntries={["/collections/people"]}>
      <Routes>
        <Route path="/collections/people" element={<PeopleFlow />} />
      </Routes>
    </MemoryRouter>,
    { router: false },
  );
}

describe("People index", () => {
  it("lays people out as circles with a name and a count", async () => {
    serveCommon();
    worker.use(
      capabilities(true),
      http.get("*/api/v1/people", () =>
        HttpResponse.json({
          total: 2,
          people: [
            { person_id: 4, name: "Ada", asset_count: 31, has_cover: true },
            { person_id: 5, asset_count: 2 },
          ],
        }),
      ),
    );

    const screen = await renderPeople();

    await expect
      .element(screen.getByRole("link", { name: "Ada" }))
      .toHaveAttribute("href", "/people/4");
    await expect.element(screen.getByRole("link", { name: t("people.unnamed") })).toBeVisible();
    await expect.element(screen.getByText("31")).toBeVisible();
  });

  it("is one sentence and a link to Processing when Person Recognition is unavailable", async () => {
    serveCommon();
    worker.use(
      capabilities(false),
      http.get("*/api/v1/people", () => HttpResponse.json({ total: 0, people: [] })),
    );

    const screen = await renderPeople();

    await expect.element(screen.getByText(t("people.unavailable.sentence"))).toBeVisible();
    await expect
      .element(screen.getByRole("link", { name: t("people.unavailable.link") }))
      .toHaveAttribute("href", "/settings/processing");
    await expect.element(screen.getByRole("alert")).not.toBeInTheDocument();
  });

  it("says nobody is recognized yet when the capability works", async () => {
    serveCommon();
    worker.use(
      capabilities(true),
      http.get("*/api/v1/people", () => HttpResponse.json({ total: 0, people: [] })),
    );

    const screen = await renderPeople();

    await expect.element(screen.getByText(t("people.empty.title"))).toBeVisible();
  });

  it("shows the failure with a retry path that recovers", async () => {
    serveCommon();
    let calls = 0;
    worker.use(
      capabilities(true),
      http.get("*/api/v1/people", () => {
        calls += 1;
        if (calls <= 2) return HttpResponse.json({ title: "Failed" }, { status: 500 });
        return HttpResponse.json({
          total: 1,
          people: [{ person_id: 9, name: "Back", asset_count: 1 }],
        });
      }),
    );

    const screen = await renderPeople();

    await expect.element(screen.getByText(t("people.loadError"))).toBeVisible();
    await screen.getByRole("button", { name: t("common.retry") }).click();
    await expect.element(screen.getByRole("link", { name: "Back" })).toBeVisible();
  });
});
