// The E2E stack's model fixtures for probe runs that need them (PROBE_ML=1):
// fakeollama (the deterministic Agent model) and fakelumen (recorded Lumen
// inference), built with Go from the repository's server/tools, as the
// Compose stack's Dockerfiles build them, and run beside the probe Server on
// loopback ports. Nothing in server/ changes.
import { execFileSync, spawn } from "node:child_process";
import { mkdirSync } from "node:fs";
import { createServer } from "node:net";
import { join, resolve } from "node:path";

const bin = resolve(".bin");
const server = resolve("../../server");

const freePort = () =>
  new Promise((done) => {
    const probe = createServer().listen(0, "127.0.0.1", () => {
      const { port } = probe.address();
      probe.close(() => done(port));
    });
  });

async function waitFor(check, what) {
  const deadline = Date.now() + 30_000;
  while (Date.now() < deadline) {
    try {
      if (await check()) return;
    } catch {}
    await new Promise((r) => setTimeout(r, 300));
  }
  throw new Error(`${what} did not start`);
}

export async function startModelFixtures() {
  mkdirSync(bin, { recursive: true });
  for (const tool of ["fakeollama", "fakelumen"]) {
    execFileSync("go", ["build", "-trimpath", "-o", join(bin, tool), `./tools/${tool}`], { cwd: server, stdio: "inherit", env: { ...process.env, CGO_ENABLED: "0" } });
  }
  const [ollamaPort, lumenPort, lumenMetricsPort] = [await freePort(), await freePort(), await freePort()];
  const children = [
    spawn(join(bin, "fakeollama"), ["-listen", `127.0.0.1:${ollamaPort}`], { stdio: "ignore" }),
    spawn(join(bin, "fakelumen"), ["-listen", `127.0.0.1:${lumenPort}`, "-metrics-listen", `127.0.0.1:${lumenMetricsPort}`], { stdio: "ignore" }),
  ];
  const ollama = `http://127.0.0.1:${ollamaPort}`;
  await waitFor(async () => (await fetch(`${ollama}/healthz`)).ok, "fakeollama");
  await waitFor(async () => (await fetch(`http://127.0.0.1:${lumenMetricsPort}/metrics`)).ok, "fakelumen");
  return {
    ollama,
    lumen: `127.0.0.1:${lumenPort}`,
    lumenMetrics: `http://127.0.0.1:${lumenMetricsPort}/metrics`,
    stop: () => children.forEach((child) => child.exitCode === null && child.kill("SIGTERM")),
  };
}
