// Ported from web/src/app/shell/navigation.test.ts (vite-plus/test to nsh/test).
import { describe, expect, test as it } from "nsh/test";
import { activeNavKey, navTargets, type NavKey } from "./navigation";

describe("activeNavKey", () => {
  const cases: [string, NavKey | null][] = [
    ["/", "assets"],
    ["/assets", "assets"],
    ["/assets/abc", "assets"],
    ["/collections/events", "events"],
    ["/collections/events/42/asset", "events"],
    ["/collections/people", "people"],
    ["/people/7", "people"],
    ["/people/7/asset", "people"],
    ["/collections/places", "places"],
    ["/collections/places/kyoto", "places"],
    ["/collections/places/kyoto/asset", "places"],
    ["/collections/map", "map"],
    ["/collections/albums", "albums"],
    ["/collections/some-album-id", "albums"],
    ["/collections/some-album-id/asset", "albums"],
    ["/collections", "albums"],
    ["/collections/folders/key", "folders"],
    ["/collections/tags/key/asset", "tags"],
    ["/collections/liked", "favourites"],
    ["/collections/pinboard", "pinboard"],
    ["/music", "music"],
    ["/music/albums/3", "music"],
    ["/collections/utilities", "utilities"],
    ["/collections/utilities/insights", "utilities"],
    ["/collections/utilities/duplicates", "utilities"],
    ["/collections/shared-links", "utilities"],
    ["/collections/trash", "trash"],
    ["/settings", "settings"],
    ["/settings/account", "settings"],
    ["/storage/9/trash", "settings"],
    ["/upload", null],
    ["/studio", null],
    ["/lumilio", null],
  ];

  // nsh/test has no it.each: one test per case.
  for (const [pathname, key] of cases) {
    it(`${pathname} belongs to ${key}`, () => {
      expect(activeNavKey(pathname)).toBe(key);
    });
  }

  it("links every destination to a path it considers its own", () => {
    for (const target of Object.values(navTargets)) {
      expect(activeNavKey(target.to)).toBe(target.key);
    }
  });
});
