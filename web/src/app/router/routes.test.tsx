import type { ReactNode } from "react";
import { beforeEach, describe, expect, it } from "vitest";
import { page } from "vitest/browser";
import { render } from "vitest-browser-react";
import {
  matchRoutes,
  MemoryRouter,
  Route,
  Routes,
  useLocation,
  type RouteObject,
} from "react-router-dom";
import { appRoutes, type RouteDefinition } from "./routes";
import {
  RedirectKeepingQuery,
  ServerMonitorRedirect,
  SettingsIndexRedirect,
} from "./legacyRedirects";

function toRouteObjects(definitions: RouteDefinition[]): RouteObject[] {
  return definitions.map((definition) =>
    definition.path === ""
      ? { index: true, element: definition.element }
      : {
          path: definition.path,
          element: definition.element,
          children: definition.children ? toRouteObjects(definition.children) : undefined,
        },
  );
}

// Every URL the app served before the light-table rebuild. Each must keep
// resolving, directly or by redirect.
const preExistingUrls = [
  "/",
  "/assets",
  "/assets/asset-1",
  "/settings",
  "/settings?tab=appearance",
  "/collections",
  "/collections/albums",
  "/collections/album-1",
  "/collections/album-1/asset-1",
  "/collections/events",
  "/collections/events/event-1",
  "/collections/events/event-1/asset-1",
  "/collections/map",
  "/collections/places",
  "/collections/places/place-1",
  "/collections/places/place-1/asset-1",
  "/collections/people",
  "/collections/utilities",
  "/collections/utilities/duplicates",
  "/collections/utilities/documents",
  "/collections/utilities/documents/asset-1",
  "/collections/folders",
  "/collections/folders/folder-1",
  "/collections/folders/folder-1/asset-1",
  "/collections/tags",
  "/collections/tags/tag-1",
  "/collections/tags/tag-1/asset-1",
  "/collections/trash",
  "/collections/trash/asset-1",
  "/collections/liked",
  "/collections/liked/asset-1",
  "/collections/pinboard",
  "/collections/shared-links",
  "/people/person-1",
  "/people/person-1/asset-1",
  "/music",
  "/music/tracks/track-1",
  "/music/albums/album-1",
  "/music/artists/artist-1",
  "/music/playlists/playlist-1",
  "/upload",
  "/studio",
  "/lumilio",
  "/server-monitor",
  "/server-monitor?tab=ml",
  "/lumen",
  "/storage",
  "/storage/repository-1/missing",
  "/storage/repository-1/missing/asset-1",
  "/storage/repository-1/trash",
  "/storage/repository-1/trash/asset-1",
];

const settingsSections = [
  "account",
  "appearance",
  "ai",
  "storage",
  "processing",
  "cloud-import",
  "users",
  "server",
  "about",
];

describe("route table", () => {
  const routeObjects = toRouteObjects(appRoutes);

  it.each(preExistingUrls)("%s still resolves", (url) => {
    expect(matchRoutes(routeObjects, url.split("?")[0])).not.toBeNull();
  });

  it.each(settingsSections)("/settings/%s is a section of the Settings area", (section) => {
    const matches = matchRoutes(routeObjects, `/settings/${section}`);
    expect(matches?.map((match) => match.route.path)).toEqual(["/settings", section]);
  });

  it("does not resolve an unknown URL", () => {
    expect(matchRoutes(routeObjects, "/no-such-page/at-all")).toBeNull();
  });
});

function LocationProbe() {
  const location = useLocation();
  return <output>{`${location.pathname}${location.search}`}</output>;
}

async function resolveRedirect(from: string, path: string, element: ReactNode) {
  const screen = await render(
    <MemoryRouter initialEntries={[from]}>
      <Routes>
        <Route path={path} element={element} />
        <Route path="*" element={<LocationProbe />} />
      </Routes>
    </MemoryRouter>,
  );
  return screen.getByRole("status");
}

describe("retired URLs", () => {
  beforeEach(async () => {
    await page.viewport(1280, 800);
  });

  it("/settings is the list of sections on a phone, not a redirect", async () => {
    await page.viewport(390, 800);
    const screen = await render(
      <MemoryRouter initialEntries={["/settings"]}>
        <Routes>
          <Route path="/settings" element={<SettingsIndexRedirect />} />
          <Route path="*" element={<LocationProbe />} />
        </Routes>
      </MemoryRouter>,
    );
    await expect.element(screen.getByRole("status")).not.toBeInTheDocument();
  });

  it.each([
    ["/settings", "/settings/account"],
    ["/settings?tab=appearance", "/settings/appearance"],
    ["/settings?tab=ai", "/settings/ai"],
    ["/settings?tab=cloud", "/settings/cloud-import"],
    ["/settings?tab=users&user=7", "/settings/users?user=7"],
    ["/settings?tab=unknown", "/settings/account"],
  ])("%s redirects to %s", async (from, to) => {
    await expect
      .element(await resolveRedirect(from, "/settings", <SettingsIndexRedirect />))
      .toHaveTextContent(to);
  });

  it.each([
    ["/server-monitor", "/settings/processing"],
    ["/server-monitor?stage=thumbnail", "/settings/processing?stage=thumbnail"],
    ["/server-monitor?tab=ml", "/lumen"],
    ["/server-monitor?tab=capabilities", "/lumen"],
  ])("%s redirects to %s", async (from, to) => {
    await expect
      .element(await resolveRedirect(from, "/server-monitor", <ServerMonitorRedirect />))
      .toHaveTextContent(to);
  });

  it("keeps the query when a page moved", async () => {
    await expect
      .element(
        await resolveRedirect(
          "/storage?location=2",
          "/storage",
          <RedirectKeepingQuery to="/settings/storage" />,
        ),
      )
      .toHaveTextContent("/settings/storage?location=2");
  });
});
