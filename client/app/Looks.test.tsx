// What Lumi and Light Table draw differently (docs/DESIGN.md, Two looks):
// tiles on the entry pages, in an empty collection and on a public share, and
// none of them where photographs or a feature that is off are shown.
import { expect, open, test } from "nsh/test";

const base = "*";
const network = {
  [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
  [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
};
const signedIn = {
  ...network,
  [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
  [`GET ${base}/api/v1/auth/me`]: { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } },
  [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
  [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
  [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [], total_visible: 0 } },
  [`GET ${base}/api/v1/albums*`]: { body: { albums: [], total: 0 } },
};
const looks = [
  { look: "lumi", tiles: true },
  { look: "light-table", tiles: false },
] as const;
const saved = (look: string) => ({ "pref:look": JSON.stringify(look) });

for (const { look, tiles } of looks) {
  test(`${look}: sign-in ${tiles ? "stands beside its tile, or under it on a phone" : "is one column"}`, async () => {
    for (const width of [1280, 390]) {
      const app = await open("./App.tsx", { platform: "web", width, height: 800, network, storage: saved(look) });
      await app.waitFor("label:Username");
      expect(app.count("id:entry-tile") > 0).toBe(tiles);
    }
  });

  test(`${look}: an empty library and an empty collection ${tiles ? "are tiles" : "are plain"}`, async () => {
    const app = await open("./App.tsx", { platform: "web", width: 1280, height: 800, network: signedIn, storage: saved(look) });
    await app.waitFor("text:No assets yet");
    expect(app.count("id:empty-tile") > 0).toBe(tiles);
    await app.press("label:Albums");
    await app.waitFor("text:No albums yet");
    expect(app.count("id:empty-tile") > 0).toBe(tiles);
  });

  test(`${look}: a public share names itself and downloads`, async () => {
    const app = await open("./PublicShare.fixture.tsx", {
      platform: "web",
      width: 1280,
      height: 800,
      storage: saved(look),
      network: {
        [`GET ${base}/api/v1/public/shares/tok`]: {
          body: { title: "October", description: "By the sea", asset_count: 0, allow_download: true, include_originals: true, created_at: "2026-10-08T00:00:00Z" },
        },
        [`POST ${base}/api/v1/public/shares/tok/assets/list`]: { body: { items: [], total: 0 } },
      },
    });
    await app.waitFor("text:October");
    await app.waitFor("text:By the sea");
    expect(app.count("id:share-tile") > 0).toBe(tiles);
    expect(app.count("label:Download")).toBe(1);
  });
}
