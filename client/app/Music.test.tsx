// Music against stubbed facts: the album page plays the album as a Server
// playback session; the dock (outside the page) shows the track, moves to the
// next one, and closes. Sound itself is the packaged-site probe's (music.spec).
import { expect, open, test } from "nsh/test";

const base = "*";
const locks = { handlers: { "locks.acquire": "1", "locks.release": null } };
type Options = NonNullable<Parameters<typeof open>[1]>;
async function openApp(options: Options) {
  try {
    return await open("./App.tsx", { ...options, host: locks });
  } catch (error) {
    if ((error as { code?: string }).code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    return await open("./App.tsx", options);
  }
}
const me = { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } };
const track = (n: number, title: string) => ({ track_id: `t${n}`, title, artist_name: "khoidauminh", album_title: "Chambers", track_number: n, disc_number: 1, duration: 200 });

test("Play album queues the album; the dock moves on, survives navigation, and closes", async () => {
  const calls: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 900,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
      [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
      [`GET ${base}/api/v1/music/playlists*`]: {
        body: { items: [{ playlist_id: "p1", title: "Roadtrip", entry_count: 2, duration_seconds: 5025, updated_at: new Date(Date.now() - 2 * 3_600_000).toISOString() }], total: 1 },
      },
      [`GET ${base}/api/v1/music/tracks*`]: { body: { items: [track(2, "Light chamber"), track(1, "Dark chamber")], total: 2 } },
      [`GET ${base}/api/v1/music/albums/al1`]: {
        body: { album_id: "al1", title: "Chambers", artists: [{ display_name: "khoidauminh" }], tracks: [track(2, "Light chamber"), track(1, "Dark chamber")] },
      },
      [`GET ${base}/api/v1/music/albums*`]: { body: { items: [{ album_id: "al1", title: "Chambers", artists: [{ display_name: "khoidauminh" }], track_count: 2 }], total: 1 } },
      [`POST ${base}/api/v1/music/playback-sessions`]: (request: { body?: string | null }) => {
        calls.push(`session ${request.body}`);
        return { body: { session_id: "s1", total_entries: 2, source_kind: "album", status: "active" } };
      },
      [`GET ${base}/api/v1/music/playback-sessions/s1/entries*`]: {
        body: {
          items: [
            { entry_id: "e1", track_id: "t1", track_title: "Dark chamber", available: true, duration: 200 },
            { entry_id: "e2", track_id: "t2", track_title: "Light chamber", available: true, duration: 200 },
          ],
          total: 2,
        },
      },
      [`DELETE ${base}/api/v1/music/playback-sessions/*`]: { status: 204, body: "" },
      [`GET ${base}/api/v1/assets/*/audio/web*`]: { status: 200, headers: { "content-type": "audio/mp4" }, body: "" },
    },
  });
  await app.press("label:Music");
  await app.waitFor("label:New playlist");
  // How long a playlist lasts and when it last changed.
  await app.waitFor("text:1:23:45");
  await app.waitFor("text:2 hours ago");
  await app.press("role:tablist >> label:Tracks");
  await app.waitFor("text:Light chamber");
  await app.press("role:tablist >> label:Albums");
  await app.press("label:Chambers");
  await app.waitFor("role:navigation >> label:Music");
  await app.press("label:Play album");
  await app.waitUntil(() => calls.length === 1);
  expect(calls[0]).toBe('session {"kind":"album","id":"al1"}');
  await app.waitFor("role:region >> text:Dark chamber");

  // The dock is the Shell's: it stays when the page changes.
  await app.press("role:navigation >> label:Music");
  await app.waitFor("role:region >> text:Dark chamber");
  await app.press("role:region >> label:Next track");
  await app.waitFor("role:region >> text:Light chamber");
  await app.press("role:region >> label:Play queue");
  await app.waitFor("role:region >> label:Dark chamber");
  await app.press("role:region >> label:Close player");
  await app.waitUntil(() => app.count("role:region") === 0);
});
