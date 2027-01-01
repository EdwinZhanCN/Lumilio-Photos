// Uploading from a desktop app: what the dialogs and drops give, through the
// queue, to the requests ext/lumilio-files is asked to send. Finding, hashing
// and sending are crates/file-upload's own tests'.
import { expect, open, test, type App } from "nsh/test";
import { identity, nativeAuth } from "./nativeAuth";

const base = "http://localhost:6680";
const GIB = 1024 * 1024 * 1024;

interface Part {
  name: string;
  path: string;
  filename: string;
  start?: number;
  end?: number;
  size: number;
  modified: number;
}
interface Sent {
  url: string;
  headers: Record<string, string>;
  fields: Record<string, string>;
  parts: Part[];
}

const file = (path: string, size = 2048, relativePath = path.split("/").pop()!) => ({ path, name: path.split("/").pop()!, relativePath, size, modified: 1000 });
const accepted = (parts: Part[]) => ({
  status: 200,
  body: JSON.stringify({
    results: parts.map(({ name, filename }) => ({ success: true, receipt_id: `r-${name}`, session_id: name.slice("single_".length), file_name: filename, content_hash: "h", status: "processing" })),
  }),
});

/** The desktop app, signed in to this computer's Server, with `files` in place of the crate's; null with --target web, which has no desktop app. */
async function openDesktop(files: Record<string, (...args: any[]) => unknown>, network = {}) {
  const sent: Sent[] = [];
  const auth = nativeAuth({
    [`GET ${base}/api/v1/auth/browser-capabilities`]: { body: { insecure_transport: false, passkey_available: false } },
    [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
    [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
    [`GET ${base}/api/v1/auth/me`]: { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } },
    [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
  });
  let app: App;
  try {
    app = await open("./App.tsx", {
      platform: "macos",
      width: 1400,
      height: 1000,
      storage: { "pref:uploadRepositoryId": JSON.stringify("repo-f") },
      modules: {
        "lumilio-desktop": { "LocalServer.start": async () => 6680, "LocalServer.stop": async () => true, "Folders.waiting": async () => null },
        "lumilio-auth": auth.module,
        "lumilio-files": {
          "Files.hash": async (path: string) => ({ hash: `hash of ${path}`, size: 2048, modified: 1000 }),
          "Files.send": async (_upload: unknown, url: string, headers: Record<string, string>, fields: Record<string, string>, parts: Part[]) => {
            sent.push({ url, headers, fields, parts });
            return accepted(parts);
          },
          ...files,
        },
      },
      network: {
        ...identity(base),
        [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
        [`GET ${base}/api/v1/health`]: { body: { status: "ok" } },
        [`GET ${base}/api/v1/storage/targets`]: { body: { targets: [{ id: "repo-f", name: "Family", role: "primary", upload: { allowed: true, reasons: [] } }] } },
        [`GET ${base}/api/v1/assets/batch/config`]: { body: { chunk_size: 5242880, max_concurrent: 2, max_in_flight_requests: 3, memory_buffer: 0, merge_concurrency: 1 } },
        [`GET ${base}/api/v1/assets/batch/operations*`]: (request: { url: string }) => ({
          body: {
            operations: decodeURIComponent(request.url.split("receipt_ids=")[1])
              .split(",")
              .map((receipt_id) => ({ receipt_id, terminal: true, success: true, status: "completed" })),
          },
        }),
        [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
        ...network,
      },
    });
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return null;
    throw error;
  }
  await app.waitFor("text:No assets yet");
  return { app, sent };
}

const openDialog = async (app: App) => {
  await app.press("label:Upload");
  await app.waitFor("label:Choose files");
};

test("chosen files are sent by path, unsupported ones left out", async () => {
  const asked: unknown[] = [];
  const opened = await openDesktop({
    "Files.choose": async (extensions: string[], kind: string) => {
      asked.push([extensions.includes(".jpg"), kind]);
      return [file("/photos/beach.jpg"), file("/photos/notes.txt")];
    },
  });
  if (!opened) return;
  const { app, sent } = opened;
  await openDialog(app);
  await app.press("label:Choose files");
  await app.waitFor("text:1 file, 2 KB, is ready to upload.");
  await app.waitFor("text:1 file was left out because its format is not supported.");
  expect(asked).toEqual([[true, "Supported formats"]]);
  await app.press("role:dialog >> label:Upload");
  await app.waitFor("text:/^1 file uploaded in /");
  expect(sent).toHaveLength(1);
  expect(sent[0].url).toBe(`${base}/api/v1/assets/batch`);
  expect(sent[0].headers.Authorization).toBe("Bearer t");
  expect(sent[0].fields).toEqual({ repository_id: "repo-f" });
  expect(sent[0].parts.map(({ path, filename, start, size, modified }) => ({ path, filename, start, size, modified }))).toEqual([
    { path: "/photos/beach.jpg", filename: "beach.jpg", start: undefined, size: 2048, modified: 1000 },
  ]);
});

test("a video goes as ranges of the size that was hashed", async () => {
  const mib = 1024 * 1024;
  let created: any;
  const opened = await openDesktop(
    {
      "Files.chooseFolder": async () => [file("/trip/day/film.mov", GIB, "trip/day/film.mov")],
      // Written since it was chosen.
      "Files.hash": async () => ({ hash: "h", size: 12 * mib, modified: 2000 }),
    },
    {
      [`POST ${base}/api/v1/assets/batch/sessions`]: (request: { body?: string | null }) => {
        created = JSON.parse(request.body ?? "{}");
        return { body: { session_id: created.session_id, status: "uploading", received_chunks: [] } };
      },
    },
  );
  if (!opened) return;
  const { app, sent } = opened;
  await openDialog(app);
  await app.press("label:Choose a folder");
  await app.waitFor("text:1 file, 1 GB, is ready to upload.");
  await app.press("role:dialog >> label:Upload");
  await app.waitUntil(() => sent.length === 3);
  expect(created).toMatchObject({ filename: "film.mov", total_size: 12 * mib, total_chunks: 3, client_fingerprint: "h" });
  const ranges = sent.map(({ parts: [part] }) => [part.start, part.end, part.size, part.modified]).toSorted((a, b) => a[0]! - b[0]!);
  expect(ranges).toEqual([
    [0, 5 * mib, 12 * mib, 2000],
    [5 * mib, 10 * mib, 12 * mib, 2000],
    [10 * mib, 12 * mib, 12 * mib, 2000],
  ]);
});

test("files dropped on the window upload to the Repository used last, or join the open dialog", async () => {
  const asked: string[][] = [];
  const opened = await openDesktop({
    "Files.at": async (uris: string[]) => {
      asked.push(uris);
      return [file("/trip/a.jpg"), file("/trip/b.jpg")];
    },
  });
  if (!opened) return;
  const { app, sent } = opened;
  await app.dropFiles("text:No assets yet", ["file:///trip"]);
  await app.waitFor("text:/^2 files uploaded in /");
  expect(asked).toEqual([["file:///trip"]]);
  expect(sent[0].fields).toEqual({ repository_id: "repo-f" });
  expect(sent[0].parts.map((part) => part.path)).toEqual(["/trip/a.jpg", "/trip/b.jpg"]);
  await openDialog(app);
  await app.dropFiles("label:Choose files", ["file:///trip"]);
  await app.waitFor("text:2 files, 4 KB, are ready to upload.");
  expect(sent).toHaveLength(1);
});

test("a drop that is no file, and files that cannot be read, say so", async () => {
  const opened = await openDesktop({
    "Files.at": async () => {
      throw new Error("/gone.jpg: No such file or directory");
    },
  });
  if (!opened) return;
  const { app, sent } = opened;
  await app.dropFiles("text:No assets yet", ["https://example.com/a.jpg"]);
  await app.waitFor("text:Only files and folders on this computer can be dropped here.");
  await app.dropFiles("text:No assets yet", ["file:///gone.jpg"]);
  await app.waitFor("text:These files cannot be read.");
  await app.waitFor("text:/gone.jpg: No such file or directory");
  expect(sent).toHaveLength(0);
});

test("a failed file is sent again with Retry", async () => {
  let tries = 0;
  const opened = await openDesktop({
    "Files.choose": async () => [file("/photos/beach.jpg")],
    "Files.send": async (_upload: unknown, _url: string, _headers: unknown, _fields: unknown, parts: Part[]) => {
      if (++tries === 1) throw new Error("Connection reset by peer");
      return accepted(parts);
    },
  });
  if (!opened) return;
  const { app } = opened;
  await openDialog(app);
  await app.press("label:Choose files");
  await app.waitFor("text:1 file, 2 KB, is ready to upload.");
  await app.press("role:dialog >> label:Upload");
  await app.waitFor("label:Retry");
  await app.press("label:Retry");
  await app.waitFor("text:/^1 file uploaded in /");
  expect(tries).toBe(2);
});

test("files the system opens the app with wait in the dialog", async () => {
  const asked: string[][] = [];
  let app: App;
  try {
    app = await open("./OpenedFiles.fixture.tsx", {
      platform: "macos",
      modules: {
        "lumilio-files": {
          "Files.open": async (paths: string[]) => {
            asked.push(paths);
            return paths.map((path) => file(path));
          },
        },
      },
      network: { "GET *": { status: 503, body: {} } },
    });
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return;
    throw error;
  }
  await app.press("label:Open");
  await app.waitFor("text:1 file, 2 KB, is ready to upload.");
  await app.waitFor("text:1 file was left out because its format is not supported.");
  expect(asked).toEqual([["/photos/beach.jpg", "/photos/notes.txt"]]);
});
