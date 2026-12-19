// The upload tray against a played host and stubbed Server (web/'s
// UploadTrayView tests and UploadProvider flows): Pause holds the requests not
// yet sent and Resume finishes the job, Retry sends the failed file again with
// the same host file, the speed graph appears once the meter has samples, a
// drop while a job is sent waits in the queue, and a blocked drop says why.
// Files are dropped (`files.dropped`); the host answers hashing and the
// multipart forms. On a manual clock, so the Server's delays hold still.
import { expect, open, test } from "nsh/test";

const base = "*";
const MiB = 1024 * 1024;
const me = { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } };
const signedIn = {
  [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
  [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
  [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
  [`GET ${base}/api/v1/auth/me`]: me,
  [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
  // A reachable Server: a drop while it does not answer is kept as blocked.
  [`GET ${base}/api/v1/health`]: { body: { status: "ok" } },
  [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
};
const primary = (allowed = true, reasons: string[] = []) => ({ body: { targets: [{ id: "repo-p", name: "primary", role: "primary", upload: { allowed, reasons } }] } });
/** One request at a time, so a held request is the only one. */
const config = (delay = 0) => ({ delay, body: { chunk_size: 5 * MiB, max_concurrent: 2, max_in_flight_requests: 1, memory_buffer: 0, merge_concurrency: 1 } });

interface FormPart {
  name: string;
  id: string;
  filename: string;
  start?: number;
  end?: number;
}
interface Form {
  fields: Record<string, string>;
  parts: FormPart[];
}
type Network = Exclude<NonNullable<NonNullable<Parameters<typeof open>[1]>["network"]>, "live">;

const dropped = (id: string, name: string, size: number, type = "image/jpeg") => ({ id, name, path: name, size, type });
/** `single_<session>` or `chunk_<session>_<i>_<n>`. */
const sessionOf = (name: string) => (name.startsWith("single_") ? name.slice("single_".length) : name.split("_")[1]);
/** The Server's answer to a part it accepted: a receipt for the file. */
const acceptedPart = (part: FormPart) => ({ success: true, receipt_id: `r-${part.id}`, session_id: sessionOf(part.name), file_name: part.filename, content_hash: "h", status: "processing" });
const accept = (form: Form) => ({ status: 200, body: { results: form.parts.map(acceptedPart) } });

/** Answers each receipt the app follows: done once `terminal()` says so. */
function operations(terminal: () => boolean = () => true) {
  return (request: { url: string }) => {
    const ids = decodeURIComponent(/receipt_ids=([^&]*)/.exec(request.url)?.[1] ?? "")
      .split(",")
      .filter(Boolean);
    return { body: { operations: ids.map((receipt_id) => ({ receipt_id, file_name: "", terminal: terminal(), success: true, status: terminal() ? "completed" : "processing" })) } };
  };
}

/** The app with the host played (headless only: `--target web` sends real files). */
async function openUploads(form: (form: Form) => unknown, network: Network) {
  const handlers = {
    "locks.acquire": "1",
    "locks.release": null,
    "files.release": null,
    "files.hash": "h",
    "upload.form": (data: unknown) => form(data as Form),
  };
  try {
    return await open("./App.tsx", { platform: "web", width: 1400, height: 1000, clock: {}, host: { handlers }, network: { ...signedIn, ...network } });
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return null;
    throw error;
  }
}

test("Pause holds the requests not yet sent, and Resume sends them and finishes the job", async () => {
  const forms: Form[] = [];
  const app = await openUploads(
    (form) => {
      forms.push(form);
      return accept(form);
    },
    {
      [`GET ${base}/api/v1/storage/targets`]: primary(),
      [`GET ${base}/api/v1/assets/batch/config`]: config(),
      // The large file's session opens slowly: Pause comes while it is open.
      [`POST ${base}/api/v1/assets/batch/sessions`]: (request: { body?: string | null }) => {
        const body = JSON.parse(request.body ?? "{}") as { session_id: string; total_chunks: number };
        return { delay: 3000, body: { session_id: body.session_id, status: "pending", received_chunks: [], bytes_received: 0, total_chunks: body.total_chunks } };
      },
      [`GET ${base}/api/v1/assets/batch/operations*`]: operations(),
    },
  );
  if (!app) return;
  await app.waitFor("text:No assets yet");
  // A small file goes in a batch; a 12 MiB one in three 5 MiB chunks.
  await app.host.send("files.dropped", { files: [dropped("small", "a.jpg", 2048), dropped("large", "clip.mp4", 12 * MiB, "video/mp4")] });
  await app.waitFor("label:Pause upload");
  await app.waitUntil(() => forms.length === 1);
  expect(forms[0]!.parts.map((part) => part.id)).toEqual(["small"]);

  await app.press("label:Pause upload");
  // The session answers; its chunks wait at the gate.
  await app.wait(6000);
  expect(forms).toHaveLength(1);
  expect(app.shows("label:Resume upload")).toBe(true);
  await app.press("label:Show details");
  await app.waitFor("text:Paused. Files already being sent will finish.");

  await app.press("label:Resume upload");
  await app.waitFor("text:/^2 files uploaded in /", { timeout: 20_000 });
  expect(forms.map((form) => form.parts[0]!.name.replace(/^chunk_[^_]+_/, "chunk_"))).toEqual([forms[0]!.parts[0]!.name, "chunk_0_3", "chunk_1_3", "chunk_2_3"]);
  expect(forms.slice(1).map((form) => [form.parts[0]!.start, form.parts[0]!.end])).toEqual([
    [0, 5 * MiB],
    [5 * MiB, 10 * MiB],
    [10 * MiB, 12 * MiB],
  ]);
});

test("Retry sends the failed file again, with the file the host kept", async () => {
  const forms: Form[] = [];
  const app = await openUploads(
    (form) => {
      forms.push(form);
      const first = forms.length === 1;
      return {
        status: 200,
        body: {
          results: form.parts.map((part) =>
            first && part.filename === "b.jpg" ? { success: false, session_id: sessionOf(part.name), file_name: "b.jpg", content_hash: "h", message: "disk full" } : acceptedPart(part),
          ),
        },
      };
    },
    {
      [`GET ${base}/api/v1/storage/targets`]: primary(),
      [`GET ${base}/api/v1/assets/batch/config`]: config(),
      [`GET ${base}/api/v1/assets/batch/operations*`]: operations(),
    },
  );
  if (!app) return;
  const released = () => app.host.calls().flatMap((call) => (call.name === "files.release" ? (call.data as { ids: string[] }).ids : []));
  await app.waitFor("text:No assets yet");
  await app.host.send("files.dropped", { files: [dropped("f-a", "a.jpg", 100), dropped("f-b", "b.jpg", 100)] });
  await app.waitFor("text:1 file failed.", { timeout: 10_000 });
  await app.waitFor("text:/^1 file uploaded in /");
  // The sent file is let go; the failed one stays with the host for Retry.
  expect(released()).toContain("f-a");
  expect(released()).not.toContain("f-b");

  await app.press("label:Retry");
  await app.waitUntil(() => forms.length === 2);
  expect(forms[1]!.parts.map((part) => [part.id, part.filename])).toEqual([["f-b", "b.jpg"]]);
  await app.waitFor("text:1 file failed.", { state: "gone", timeout: 10_000 });
  await app.waitFor("text:/^1 file uploaded in /");
  await app.waitUntil(() => released().includes("f-b"));
});

test("the speed graph appears once the meter has samples, and stays as the record", async () => {
  let processed = false;
  const app = await openUploads(accept, {
    [`GET ${base}/api/v1/storage/targets`]: primary(),
    // Nothing moves until the configuration comes.
    [`GET ${base}/api/v1/assets/batch/config`]: config(3000),
    [`POST ${base}/api/v1/assets/batch/sessions`]: (request: { body?: string | null }) => {
      const body = JSON.parse(request.body ?? "{}") as { session_id: string; total_chunks: number };
      return { body: { session_id: body.session_id, status: "pending", received_chunks: [], bytes_received: 0, total_chunks: body.total_chunks } };
    },
    [`GET ${base}/api/v1/assets/batch/operations*`]: operations(() => processed),
  });
  if (!app) return;
  await app.waitFor("text:No assets yet");
  await app.host.send("files.dropped", { files: [dropped("large", "clip.mp4", 12 * MiB, "video/mp4")] });
  await app.waitFor("label:Show details");
  await app.press("label:Show details");
  // The frame is the progress bar; no record is drawn before a sample.
  await app.waitFor("label:Upload progress");
  expect(app.shows("id:upload-speed-graph")).toBe(false);
  await app.waitFor("text:Time left");

  // The chunks go, the meter samples them, and the job waits for its receipt.
  await app.wait(5000);
  await app.waitFor("id:upload-speed-graph");
  expect(app.shows("text:/^Uploading 1 file/")).toBe(true);

  processed = true;
  await app.waitFor("text:/^1 file uploaded in /", { timeout: 10_000 });
  expect(app.shows("id:upload-speed-graph")).toBe(true);
});

test("a drop while a job is sent waits in the queue, then runs", async () => {
  const forms: Form[] = [];
  const app = await openUploads(
    (form) => {
      forms.push(form);
      return accept(form);
    },
    {
      [`GET ${base}/api/v1/storage/targets`]: primary(),
      [`GET ${base}/api/v1/assets/batch/config`]: config(2000),
      [`GET ${base}/api/v1/assets/batch/operations*`]: operations(),
    },
  );
  if (!app) return;
  await app.waitFor("text:No assets yet");
  await app.host.send("files.dropped", { files: [dropped("f-a", "a.jpg", 100)] });
  await app.host.send("files.dropped", { files: [dropped("f-b", "b.jpg", 100)] });
  await app.waitFor("text:Waiting for the upload before it.");
  expect(app.shows("label:Cancel upload")).toBe(true);
  expect(forms).toHaveLength(0);

  await app.waitUntil(() => app.count("text:/^1 file uploaded in /") === 2, { timeout: 20_000 });
  expect(forms.map((form) => form.parts[0]!.id)).toEqual(["f-a", "f-b"]);
  expect(app.shows("text:Waiting for the upload before it.")).toBe(false);
});

test("a drop the Repository will not take is kept as blocked, says why, and Retry sends it once it can", async () => {
  const forms: Form[] = [];
  let lowSpace = true;
  const app = await openUploads(
    (form) => {
      forms.push(form);
      return accept(form);
    },
    {
      [`GET ${base}/api/v1/storage/targets`]: () => (lowSpace ? primary(false, ["low_space"]) : primary()),
      [`GET ${base}/api/v1/assets/batch/config`]: config(),
      [`GET ${base}/api/v1/assets/batch/operations*`]: operations(),
    },
  );
  if (!app) return;
  await app.waitFor("text:No assets yet");
  await app.host.send("files.dropped", { files: [dropped("f-a", "a.jpg", 100)] });
  await app.waitFor("text:1 file was not sent.");
  await app.waitFor("text:/^This Repository is paused because its Storage Location is low on writable space/");
  expect(forms).toHaveLength(0);

  lowSpace = false;
  await app.press("label:Retry");
  await app.waitFor("text:/^1 file uploaded in /", { timeout: 10_000 });
  expect(forms.map((form) => form.parts[0]!.id)).toEqual(["f-a"]);
});
