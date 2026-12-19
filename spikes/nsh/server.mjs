// The frozen Server image under rootless Podman, serving a packaged probe as
// web_root on a loopback port, with state in a throwaway volume.
import { execFileSync, spawn } from "node:child_process";
import { createWriteStream } from "node:fs";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";

export const image = process.env.LUMILIO_SERVER_IMAGE ?? "localhost/lumilio-photos-demo:44d47d07";

/** `bundle` null serves the image's own frozen web/ build. */
export async function launch(bundle, { accessTtl = "15m", mediaTtl = "10m", lumen = null } = {}) {
  const port = await new Promise((done) => {
    const probe = createServer().listen(0, "127.0.0.1", () => {
      const { port } = probe.address();
      probe.close(() => done(port));
    });
  });
  const origin = `http://127.0.0.1:${port}`;
  const name = `lumilio-probe-${process.pid}-${port}`;
  const scratch = await mkdtemp(join(tmpdir(), "lumilio-probe-"));
  const config = join(scratch, "probe.toml");
  const log = createWriteStream(join(scratch, "server.log"));
  const base = execFileSync("podman", ["run", "--rm", "--entrypoint", "cat", image, "/app/config/docker-http.toml"]).toString();
  await writeFile(config, base
    .replace(/^listen = .*$/m, `listen = "127.0.0.1:${port}"`)
    .replace(/^access_token_ttl = .*$/m, `access_token_ttl = "${accessTtl}"`)
    .replace(/^media_token_ttl = .*$/m, `media_token_ttl = "${mediaTtl}"`)
    // With the model fixtures: the one Lumen node is fakelumen, as on the E2E stack.
    .replace(/^discovery_mdns_enabled = .*$/m, lumen ? "discovery_mdns_enabled = false" : "$&")
    .replace(/^discovery_static_nodes = .*$/m, lumen ? `discovery_static_nodes = ["${lumen}"]` : "$&")
    .replace(/^connect_timeout = .*$/m, lumen ? `connect_timeout = "5s"` : "$&")
    .replace(/^discovery_enabled = .*$/m, lumen ? "discovery_enabled = true" : "$&"));
  execFileSync("podman", ["volume", "create", name]);
  let child;
  // The Server's run command, also handed to specs that start a new Server
  // generation themselves (a reinstall).
  const runArgs = [
    "run", "--rm", "--name", name, "--network", "host", "--security-opt", "label=disable",
    "-v", `${config}:/app/config/probe.toml:ro`, ...(bundle ? ["-v", `${resolve(bundle)}:/app/web:ro`] : []), "-v", `${name}:/data`,
    image, "server", "--config", "/app/config/probe.toml",
  ];
  async function start() {
    child = spawn("podman", runArgs, { stdio: ["ignore", "pipe", "pipe"] });
    child.stdout.pipe(log, { end: false });
    child.stderr.pipe(log, { end: false });
    const deadline = Date.now() + 120000;
    while (Date.now() < deadline) {
      try {
        if ((await fetch(origin + "/api/v1/health/ready")).ok) return;
      } catch {}
      await new Promise((r) => setTimeout(r, 500));
    }
    throw new Error("Server did not become ready; see " + join(scratch, "server.log"));
  }
  async function stop() {
    if (!child || child.exitCode !== null) return;
    const exited = new Promise((r) => child.once("exit", r));
    execFileSync("podman", ["stop", "-t", "5", name]);
    await exited;
  }
  async function api(path, init = {}, token) {
    const json = init.body && !(init.body instanceof FormData);
    const headers = { ...(json ? { "content-type": "application/json" } : {}), ...init.headers };
    if (token) headers.authorization = "Bearer " + token;
    const response = await fetch(origin + path, { ...init, headers });
    const body = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(`${path}: ${response.status} ${JSON.stringify(body)}`);
    return body;
  }
  /** First admin plus a primary repository, through the setup API. */
  async function bootstrap(username, password) {
    const { token } = await api("/api/v1/auth/register/start", { method: "POST", body: JSON.stringify({ username, password }) });
    const { repository } = await api("/api/v1/setup/primary-repository", {
      method: "POST", body: JSON.stringify({ name: "Probe", storage_strategy: "flat" }),
    }, token);
    return { token, repositoryId: repository.id };
  }
  async function dispose(keepLogs = false) {
    await stop().catch(() => {});
    try { execFileSync("podman", ["volume", "rm", "-f", name]); } catch {}
    log.end();
    if (keepLogs) console.log("Server log kept in", scratch);
    else await rm(scratch, { recursive: true });
  }
  await start();
  return { origin, name, runArgs, logPath: join(scratch, "server.log"), start, stop, api, bootstrap, dispose };
}
