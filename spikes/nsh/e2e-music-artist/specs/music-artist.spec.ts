// A probe-stack check, not a frozen spec: against the frozen Server, the
// artist page lists the artist's tracks and plays them; the dock's mute and
// volume reach the audio, repeat-all wraps from the last track to the first,
// a reload restores the saved queue paused,
// Edit artist renames the artist at its revision, and the track page keeps a
// corrected title as an override until Reset, and its Like and rating; a
// playlist reorders, loses an entry, is renamed and deleted; lyrics save,
// and Now playing follows and seeks by them. The tagged tones of
// music.spec stand in; its own run, as music.spec counts every track the
// Server has.
import { readFileSync } from "node:fs";
import path from "node:path";
import { expect, test } from "../../e2e-music/fixtures/test";
import { LoginPage } from "../../e2e-music/pages/login.page";
import { api, baseURL } from "../../e2e-music/support/api";
import { smokeAsset } from "../../e2e-music/support/assets";

type Track = { artist_name?: string; artists?: { artist_id: string; display_name: string }[] };
type Artist = { artist_id: string; display_name: string; track_count?: number };

test("the artist page plays the artist, the dock sets volume and repeat, and Edit artist renames", async ({ page, request, workspace }) => {
  test.setTimeout(180_000);
  const receipts: string[] = [];
  for (const id of ["bandcamp-khoidauminh-remastered-01", "bandcamp-khoidauminh-remastered-02"]) {
    const file = smokeAsset(id);
    const response = await request.post(`${baseURL}/api/v1/assets`, {
      headers: { authorization: `Bearer ${workspace.token}` },
      multipart: { repository_id: workspace.repositoryId, file: { name: path.basename(file), mimeType: "audio/mp4", buffer: readFileSync(file) } },
    });
    expect(response.ok()).toBeTruthy();
    receipts.push(((await response.json()) as { receipt_id: string }).receipt_id);
  }
  let artist: Artist | undefined;
  await expect(async () => {
    const artists = await api<{ items?: Artist[] }>("/api/v1/music/artists?limit=100", { token: workspace.token });
    artist = (artists.items ?? []).find((candidate) => candidate.display_name === "khoidauminh");
    expect(artist?.track_count).toBe(2);
  }).toPass({ timeout: 120_000 });

  await page.addInitScript(() => {
    const Native = window.Audio;
    const made: HTMLAudioElement[] = ((window as unknown as { __audios: HTMLAudioElement[] }).__audios = []);
    window.Audio = function (src?: string) {
      const element = new Native(src);
      made.push(element);
      return element;
    } as unknown as typeof Audio;
  });
  const newest = <T>(read: string) => page.evaluate((source) => new Function("element", `return ${source}`)((window as unknown as { __audios: HTMLAudioElement[] }).__audios.at(-1)) as T, read);

  await new LoginPage(page).signIn(workspace.username, workspace.password);
  await page.goto("/music");
  await page.getByRole("radio", { name: "Artists", exact: true }).click();
  await page.getByRole("link", { name: "khoidauminh", exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`/music/artists/${artist!.artist_id}$`));
  await expect(page.getByRole("heading", { name: "khoidauminh", exact: true })).toBeVisible();
  const rows = page.getByRole("table", { name: "Tracks" }).getByRole("row");
  await expect(rows).toHaveCount(3);
  // The Server's order: the dock follows it.
  const titles = await Promise.all([1, 2].map(async (index) => (await rows.nth(index).getByRole("cell").first().innerText()).split("\n")[0]!.trim()));
  expect([...titles].sort()).toEqual(["Dark chamber", "Light chamber"]);

  await page.getByRole("button", { name: "Play", exact: true }).click();
  const dock = page.getByRole("region", { name: "Music player", exact: true });
  await expect(dock.getByText(titles[0]!, { exact: true })).toBeVisible();
  await expect.poll(() => newest<boolean>("!element.paused && !element.error"), { timeout: 30_000 }).toBe(true);
  await expect.poll(() => newest<number>("element.volume")).toBeCloseTo(0.8, 2);
  await dock.getByRole("button", { name: "Mute", exact: true }).click();
  await expect.poll(() => newest<number>("element.volume")).toBe(0);
  await dock.getByRole("button", { name: "Unmute", exact: true }).click();
  await expect.poll(() => newest<number>("element.volume")).toBeCloseTo(0.8, 2);
  const repeat = dock.getByRole("button", { name: "Repeat", exact: true });
  await expect(repeat).toHaveAttribute("aria-pressed", "false");
  await repeat.click();
  await expect(repeat).toHaveAttribute("aria-pressed", "true");
  // Repeat all wraps: from the last track, Next plays the first.
  await dock.getByRole("button", { name: "Next track", exact: true }).click();
  await expect(dock.getByText(titles[1]!, { exact: true })).toBeVisible();
  await dock.getByRole("button", { name: "Next track", exact: true }).click();
  await expect(dock.getByText(titles[0]!, { exact: true })).toBeVisible();
  // Saved playback: after a save (every 3 s), a reload restores the queue
  // paused on the same track with repeat kept; Play resumes it.
  await page.waitForTimeout(3500);
  await page.reload();
  await expect(dock.getByText(titles[0]!, { exact: true })).toBeVisible();
  await expect(dock.getByRole("button", { name: "Play", exact: true })).toBeVisible();
  await expect(dock.getByRole("button", { name: "Repeat", exact: true })).toHaveAttribute("aria-pressed", "true");
  await dock.getByRole("button", { name: "Play", exact: true }).click();
  await expect.poll(() => newest<boolean>("!element.paused && !element.error"), { timeout: 30_000 }).toBe(true);
  await dock.getByRole("button", { name: "Close player", exact: true }).click();

  await page.getByRole("button", { name: "Edit artist", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "Edit artist" });
  await dialog.getByRole("textbox", { name: "Artist", exact: true }).fill("Khoi Dau Minh");
  await dialog.getByRole("button", { name: "Save changes", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Khoi Dau Minh", exact: true })).toBeVisible();
  await expect(dialog).toBeHidden();
  const renamed = await api<Artist>(`/api/v1/music/artists/${artist!.artist_id}`, { token: workspace.token });
  expect(renamed.display_name).toBe("Khoi Dau Minh");

  // The track page: its facts, a corrected title kept as an override, and Reset.
  await page.getByRole("button", { name: `Track details: ${titles[0]}`, exact: true }).click();
  await expect(page).toHaveURL(/\/music\/tracks\/[^/]+$/);
  const trackId = page.url().split("/").pop()!;
  await expect(page.getByRole("heading", { name: titles[0]!, exact: true })).toBeVisible();
  await expect(page.getByRole("list", { name: "Details" })).toContainText(".m4a");
  // Like and a rating are the Asset's.
  await page.getByRole("button", { name: "Like", exact: true }).click();
  await expect(page.getByRole("button", { name: "Unlike", exact: true })).toHaveAttribute("aria-pressed", "true");
  await page.getByRole("group", { name: "Rating" }).getByRole("button", { name: "Rate 4 stars", exact: true }).click();
  await expect.poll(async () => (await api<{ rating?: number; liked?: boolean }>(`/api/v1/music/tracks/${page.url().split("/").pop()}`, { token: workspace.token })).rating).toBe(4);
  expect((await api<{ liked?: boolean }>(`/api/v1/music/tracks/${page.url().split("/").pop()}`, { token: workspace.token })).liked).toBe(true);
  // Lyrics: LRC saved at the lyrics' revision.
  const lyricsGroup = page.getByRole("group", { name: "Lyrics" });
  await lyricsGroup.getByRole("textbox", { name: "Lyrics", exact: true }).fill("[00:01.00]First line\n[00:05.00]Second line");
  await lyricsGroup.getByRole("button", { name: "Save changes", exact: true }).click();
  await expect.poll(async () => (await api<{ content?: string }>(`/api/v1/music/tracks/${trackId}/lyrics`, { token: workspace.token })).content).toBe("[00:01.00]First line\n[00:05.00]Second line");
  // Now playing follows the timed lyrics: playing this track, its sheet
  // shows them, and a line pressed seeks there (the line becomes current).
  await page.getByRole("button", { name: "Play", exact: true }).click();
  const playerDock = page.getByRole("region", { name: "Music player", exact: true });
  await playerDock.getByRole("button", { name: "Now playing", exact: true }).click();
  const sheet = page.getByRole("dialog", { name: "Now playing" });
  await expect(sheet.getByRole("button", { name: "Second line", exact: true })).toBeVisible();
  await sheet.getByRole("button", { name: "Second line", exact: true }).click();
  await expect.poll(() => newest<number>("element.currentTime"), { timeout: 15_000 }).toBeGreaterThanOrEqual(5);
  await expect(sheet.getByRole("button", { name: "Second line", exact: true })).toHaveAttribute("aria-selected", "true");
  await page.keyboard.press("Escape");
  await expect(sheet).toHaveCount(0);
  await playerDock.getByRole("button", { name: "Close player", exact: true }).click();
  const metadata = page.getByRole("group", { name: "Correct metadata" });
  await metadata.getByRole("textbox", { name: "Title", exact: true }).fill(`${titles[0]} (corrected)`);
  await metadata.getByRole("button", { name: "Save changes", exact: true }).click();
  await expect(page.getByRole("heading", { name: `${titles[0]} (corrected)`, exact: true })).toBeVisible();
  const corrected = await api<{ title: string; overrides?: string[] }>(`/api/v1/music/tracks/${trackId}`, { token: workspace.token });
  expect(corrected.title).toBe(`${titles[0]} (corrected)`);
  expect(corrected.overrides?.length).toBeGreaterThan(0);
  await page.getByRole("button", { name: "Reset", exact: true }).click();
  await page.getByRole("alertdialog", { name: "Reset this Track?" }).getByRole("button", { name: "Reset", exact: true }).click();
  await expect(page.getByRole("heading", { name: titles[0]!, exact: true })).toBeVisible();
  expect((await api<{ title: string }>(`/api/v1/music/tracks/${trackId}`, { token: workspace.token })).title).toBe(titles[0]);

  // Add to playlist from the track page: Create playlist adds the track to it.
  await page.getByRole("button", { name: "Add to playlist", exact: true }).click();
  const adding = page.getByRole("dialog", { name: "Add to playlist" });
  await adding.getByRole("button", { name: "Create playlist", exact: true }).click();
  const creating = page.getByRole("dialog", { name: "Create playlist" });
  await creating.getByRole("textbox", { name: "Playlist title", exact: true }).fill("Made here");
  await creating.getByRole("button", { name: "Create playlist", exact: true }).click();
  await expect(creating).toHaveCount(0);
  const lists = await api<{ items?: { playlist_id: string; title: string }[] }>("/api/v1/music/playlists", { token: workspace.token });
  const made = lists.items!.find((item) => item.title === "Made here")!;
  const madeEntries = await api<{ items?: { track?: { track_id?: string } }[] }>(`/api/v1/music/playlists/${made.playlist_id}/entries`, { token: workspace.token });
  expect(madeEntries.items?.map((entry) => entry.track?.track_id)).toEqual([trackId]);

  // A playlist of both tracks (seeded through the API): move the second up,
  // remove one, edit its title, then delete it; the Server keeps each change.
  type Playlist = { playlist_id: string; revision: number; title: string };
  type Entries = { items?: { entry_id: string; track?: { title?: string } }[] };
  const created = await api<Playlist>("/api/v1/music/playlists", { method: "POST", token: workspace.token, body: JSON.stringify({ title: "Probe list" }) });
  // All tracks: the correction above (like web/'s, every field) re-linked
  // its track to an artist under the file's name, apart from the renamed one.
  const tracks = await api<{ items?: { track_id: string; title: string }[] }>("/api/v1/music/tracks?limit=100", { token: workspace.token });
  const ordered = titles.map((title) => tracks.items!.find((item) => item.title === title)!);
  for (const item of ordered) {
    const current = await api<Playlist>(`/api/v1/music/playlists/${created.playlist_id}`, { token: workspace.token });
    await api(`/api/v1/music/playlists/${created.playlist_id}/entries`, { method: "POST", token: workspace.token, body: JSON.stringify({ track_id: item.track_id, revision: current.revision, idempotency_key: crypto.randomUUID() }) });
  }
  const order = async () => ((await api<Entries>(`/api/v1/music/playlists/${created.playlist_id}/entries?limit=50`, { token: workspace.token })).items ?? []).map((entry) => entry.track?.title);
  expect(await order()).toEqual(titles);
  await page.goto(`/music/playlists/${created.playlist_id}`);
  await expect(page.getByRole("heading", { name: "Probe list", exact: true })).toBeVisible();
  await page.getByRole("button", { name: `Move ${titles[1]} up`, exact: true }).click();
  await expect.poll(order).toEqual([titles[1], titles[0]]);
  await page.getByRole("button", { name: `Remove entry: ${titles[0]}`, exact: true }).click();
  await expect.poll(order).toEqual([titles[1]]);
  await page.getByRole("button", { name: "Edit playlist", exact: true }).click();
  const edit = page.getByRole("dialog", { name: "Edit playlist" });
  await edit.getByRole("textbox", { name: "Playlist title", exact: true }).fill("Probe list, edited");
  await edit.getByRole("button", { name: "Save changes", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Probe list, edited", exact: true })).toBeVisible();
  expect((await api<Playlist>(`/api/v1/music/playlists/${created.playlist_id}`, { token: workspace.token })).title).toBe("Probe list, edited");
  await expect(edit).toHaveCount(0);
  await page.getByRole("button", { name: "Delete playlist", exact: true }).click();
  await page.getByRole("alertdialog", { name: "Delete this playlist?" }).getByRole("button", { name: "Delete playlist", exact: true }).click();
  await expect(page).toHaveURL(/\/music$/);
  const gone = await fetch(`${baseURL}/api/v1/music/playlists/${created.playlist_id}`, { headers: { authorization: `Bearer ${workspace.token}` } });
  expect(gone.status).toBe(404);
});
