// The probe's stand-in for web/e2e/support/container.ts: the same helpers on
// the probe's one Server container under Podman (PROBE_CONTAINER).
import { execFileSync, spawn, spawnSync } from "node:child_process";

const name = () => process.env.PROBE_CONTAINER!;

export function container(...command: string[]): string {
  return execFileSync("podman", ["exec", name(), ...command], { encoding: "utf8" }).trim();
}

export function containerChecksum(path: string): string {
  return container("sha256sum", path).split(" ")[0] ?? "";
}

export function containerFiles(directory: string): string[] {
  return container("find", directory, "-type", "f").split("\n").filter(Boolean);
}

export async function waitForServerReady(timeoutMs = 180_000): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      if ((await fetch(`${process.env.LUMILIO_E2E_BASE_URL}/api/v1/health/ready`)).ok) return;
    } catch {}
    await new Promise((resolve) => setTimeout(resolve, 1_000));
  }
  throw new Error("the Server did not become ready");
}

/** Restarts the Server process; the volume, catalog and secrets stay. */
export async function restartServer(): Promise<void> {
  execFileSync("podman", ["restart", "-t", "10", name()], { stdio: "inherit" });
  await waitForServerReady();
}

/**
 * A reinstall over kept media: the Server stops (its `--rm` container goes),
 * a one-off container of the same image empties the app state (catalog,
 * queue, secrets, logs, backups) on the same volume, and a new Server
 * generation starts with the setup's run command. Nothing under
 * /data/storage is touched. The new process belongs to this worker; the
 * setup's dispose stops the container by name.
 */
export async function reinstallKeepingStorage(): Promise<void> {
  execFileSync("podman", ["stop", "-t", "10", name()], { stdio: "inherit" });
  for (let i = 0; i < 30; i++) {
    const exists = spawnSync("podman", ["container", "exists", name()]).status === 0;
    if (!exists) break;
    await new Promise((resolve) => setTimeout(resolve, 500));
  }
  execFileSync("podman", ["run", "--rm", "--user", "root", "-v", `${name()}:/data`, "--entrypoint", "sh", process.env.PROBE_IMAGE!, "-c", "rm -rf /data/app-state/* /data/app-state/.[!.]*"], { stdio: "inherit" });
  const runArgs = JSON.parse(process.env.PROBE_RUN_ARGS!) as string[];
  spawn("podman", runArgs, { stdio: "ignore" }).unref();
  await waitForServerReady();
}
