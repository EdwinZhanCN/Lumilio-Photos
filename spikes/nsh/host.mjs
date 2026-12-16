// Phase 1: frontend/host/host.js in Chromium with a stand-in player, every
// host function checked against a loopback sink and Node's BLAKE3 (the same
// frozen crate).
import assert from "node:assert/strict";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { chromium } from "playwright";
import { initSync, StreamingHasher } from "../../web/src/wasm/blake3/blake3_wasm.js";

initSync({ module: await readFile("../../web/src/wasm/blake3/blake3_wasm_bg.wasm") });
const blake3 = (buffer) => {
  const hasher = new StreamingHasher();
  hasher.update(buffer);
  return hasher.finalize();
};

const scratch = await mkdtemp(join(tmpdir(), "lumilio-host-"));
const small = Buffer.from("lumilio host probe\n".repeat(1000));
const large = Buffer.alloc(13 * 1024 * 1024 + 7, 7);
large.write("tail", large.length - 4);
await writeFile(join(scratch, "small.txt"), small);
await writeFile(join(scratch, "large.bin"), large);
await mkdir(join(scratch, "album", "nested"), { recursive: true });
for (let i = 0; i < 6; i++) await writeFile(join(scratch, "album", i % 2 ? "nested" : "", `f${i}.txt`), `file ${i}`);

const hostJs = await readFile("../../frontend/host/host.js", "utf8");
const page = `<!doctype html><meta charset="utf-8"><body><script type="module">
import { createHost } from "/host.js";
window.events = [];
window.host = await createHost({ hostEvent: (name, payload) => window.events.push([name, payload]) });
window.ready = true;
</script></body>`;
const received = [];
let slow = false;
const server = createServer(async (req, res) => {
  if (req.url === "/") return res.writeHead(200, { "content-type": "text/html" }).end(page);
  if (req.url === "/host.js") return res.writeHead(200, { "content-type": "text/javascript" }).end(hostJs);
  if (req.url === "/file.bin") return res.writeHead(200, { "content-type": "application/octet-stream" }).end(small);
  if (req.url.startsWith("/sink")) {
    const chunks = [];
    for await (const c of req) {
      chunks.push(c);
      if (slow) await new Promise((r) => setTimeout(r, 50));
    }
    received.push({ range: req.headers["content-range"], hash: req.headers["x-content-hash"], auth: req.headers.authorization, body: Buffer.concat(chunks) });
    return res.writeHead(204).end();
  }
  res.writeHead(404).end();
});
await new Promise((ready) => server.listen(0, "127.0.0.1", ready));
const origin = "http://localhost:" + server.address().port;
const browser = await chromium.launch();
const results = {};
try {
  const context = await browser.newContext({ acceptDownloads: true });
  const tab = await context.newPage();
  tab.on("pageerror", (e) => console.error("pageerror", e.message));
  await tab.goto(origin);
  await tab.waitForFunction(() => window.ready);
  const call = (name, data) => tab.evaluate(([n, d]) => window.host.call(n, d), [name, data]);

  // Locks: a second holder waits for the first.
  results.locks = await tab.evaluate(async () => {
    const order = [];
    const a = await window.host.call("locks.acquire", "x");
    const second = window.host.call("locks.acquire", "x").then((id) => { order.push("b"); return id; });
    await new Promise((r) => setTimeout(r, 50));
    order.push("a released");
    window.host.call("locks.release", a);
    window.host.call("locks.release", await second);
    return order;
  });
  assert.deepEqual(results.locks, ["a released", "b"]);

  // Pick two files; hash both in the worker.
  const chooser = tab.waitForEvent("filechooser");
  const picking = tab.evaluate(() => window.host.call("files.pick", { kind: "files" }));
  await (await chooser).setFiles([join(scratch, "small.txt"), join(scratch, "large.bin")]);
  const { files } = await picking;
  assert.deepEqual(files.map((f) => [f.name, f.size]), [["small.txt", small.length], ["large.bin", large.length]]);
  const hashStart = Date.now();
  const digests = [await call("files.hash", { id: files[0].id }), await call("files.hash", { id: files[1].id })];
  results.hash = { ms: Date.now() - hashStart, match: digests[0] === blake3(small) && digests[1] === blake3(large) };
  assert.ok(results.hash.match, "Worker hashes differ from Node's BLAKE3");

  // Upload the large file in 4 MiB chunks with progress, auth header and the digest.
  received.length = 0;
  await tab.evaluate(() => { window.events.length = 0; });
  await call("upload.send", { uploadId: "u1", id: files[1].id, url: "/sink", headers: { Authorization: "Bearer t" }, chunkSize: 4 * 1024 * 1024 });
  const progress = await tab.evaluate(() => window.events.filter(([n]) => n === "upload.progress").map(([, p]) => p.sent));
  results.upload = { chunks: received.length, ranges: received.map((r) => r.range), progress };
  assert.equal(Buffer.concat(received.map((r) => r.body)).equals(large), true);
  assert.equal(received.at(-1).hash, blake3(large));
  assert.ok(received.every((r) => r.auth === "Bearer t"));
  assert.equal(progress.at(-1), large.length);

  // Abort mid-file: the request in flight ends and the call rejects.
  received.length = 0;
  slow = true;
  const run = tab.evaluate((id) => window.host.call("upload.send", { uploadId: "u3", id, url: "/sink", chunkSize: 1024 * 1024 })
    .then(() => "finished", (e) => "rejected: " + e.message), files[1].id);
  await new Promise((r) => setTimeout(r, 400));
  await call("upload.abort", { uploadId: "u3" });
  const abortedResult = await run;
  slow = false;
  results.abort = { result: abortedResult, chunksAccepted: received.length, of: Math.ceil(large.length / (1024 * 1024)) };
  assert.match(abortedResult, /aborted/);
  assert.ok(received.length < results.abort.of, "Abort did not stop the upload");

  // Pick a folder: paths inside it.
  const folderChooser = tab.waitForEvent("filechooser");
  const folderPick = tab.evaluate(() => window.host.call("files.pick", { kind: "folder" }));
  await (await folderChooser).setFiles(join(scratch, "album"));
  const folder = await folderPick;
  results.folder = folder.files.map((f) => f.path).sort();
  assert.equal(folder.files.length, 6);

  // Drop the folder: walked, with paths, as one event.
  await tab.evaluate(() => { window.events.length = 0; });
  const cdp = await context.newCDPSession(tab);
  for (const type of ["dragEnter", "dragOver", "drop"]) {
    await cdp.send("Input.dispatchDragEvent", { type, x: 20, y: 20, data: { items: [], files: [join(scratch, "album")], dragOperationsMask: 1 } });
  }
  await tab.waitForFunction(() => window.events.some(([n]) => n === "files.dropped"));
  results.drop = (await tab.evaluate(() => window.events.find(([n]) => n === "files.dropped")[1].files.map((f) => f.path))).sort();
  assert.equal(results.drop.length, 6);

  // Download a same-origin URL with a file name.
  const downloading = tab.waitForEvent("download");
  await call("download.url", { url: "/file.bin", filename: "original.txt" });
  const download = await downloading;
  results.download = download.suggestedFilename();
  assert.equal(results.download, "original.txt");

  // WebAuthn JSON in and out on a virtual authenticator, from a click.
  await cdp.send("WebAuthn.enable");
  await cdp.send("WebAuthn.addVirtualAuthenticator", { options: { protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true, isUserVerified: true } });
  const challenge = Buffer.from("challenge-0123456789abcdef").toString("base64url");
  const created = await tab.evaluate(async (challenge) => window.host.call("webauthn.create", { publicKey: {
    challenge, rp: { name: "Lumilio probe", id: "localhost" }, user: { id: "dXNlcg", name: "probe", displayName: "Probe" },
    pubKeyCredParams: [{ type: "public-key", alg: -7 }], authenticatorSelection: { residentKey: "required", userVerification: "required" },
  } }), challenge);
  const asserted = await tab.evaluate(async ([challenge, id]) => window.host.call("webauthn.get", { publicKey: {
    challenge, rpId: "localhost", allowCredentials: [{ type: "public-key", id }], userVerification: "required",
  } }), [challenge, created.id]);
  results.webauthn = { created: created.type, sameCredential: asserted.id === created.id, clientData: JSON.parse(Buffer.from(asserted.response.clientDataJSON, "base64url")).type };
  assert.equal(results.webauthn.clientData, "webauthn.get");
  assert.ok(results.webauthn.sameCredential);

  console.log(results);
  console.log("Host probe passed");
} finally {
  await browser.close();
  server.close();
  await rm(scratch, { recursive: true });
}
