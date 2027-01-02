// Starts the packaged sandbox app (`task desktop:sandbox`) from nothing: takes
// away its data and sign-ins, opens it, creates its administrator and Primary
// Repository through the API of the server it runs, and fills the library from
// Lumilio-Assets. Everything here belongs to the sandbox's id; the installed
// app and the user's library do not.
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync, rmSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { fetchLibrary, fillLibrary } from "./desktop-library.mjs";
import { account } from "./desktop-sandbox-account.mjs";

const id = "photos.lumilio.app.sandbox";
const client = join(dirname(fileURLToPath(import.meta.url)), "..");
const app = join(client, ".nsh/desktop-sandbox/Lumilio Photos Sandbox.app");
const data = join(homedir(), "Library/Application Support", id);
const manifest = join(data, "server/server.toml");

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

/** Whether `command` succeeds; its output is dropped. */
function succeeds(command, ...args) {
  try {
    execFileSync(command, args, { stdio: "ignore" });
    return true;
  } catch {
    return false;
  }
}

async function until(what, check) {
  for (let left = 120; left > 0; left--) {
    const value = await check();
    if (value) return value;
    await sleep(500);
  }
  throw new Error(`timed out: ${what}`);
}

// Whichever checkout packaged it: they share the id, and so the data.
const processes = "Lumilio Photos Sandbox[.]app/Contents/MacOS/";
const running = () => succeeds("pgrep", "-f", processes);

/** Ends the app; its server ends with it. */
async function quit() {
  succeeds("pkill", "-f", `${processes}Lumilio`);
  await until("the sandbox app did not end", () => !running());
}

async function open() {
  // macOS refuses (-600) while it still counts an app that just ended as running.
  await until("macOS did not open the sandbox app", () => succeeds("open", app));
  return until("the sandbox server did not start", async () => {
    if (!existsSync(manifest)) return;
    const listen = /^listen = "(127\.0\.0\.1:\d+)"$/m.exec(readFileSync(manifest, "utf8"))?.[1];
    if (!listen) return;
    const ready = await fetch(`http://${listen}/api/v1/health/ready`).catch(() => undefined);
    return ready?.ok ? `http://${listen}` : undefined;
  });
}

async function post(url, body, token) {
  const response = await fetch(url, {
    method: "POST",
    headers: { "content-type": "application/json", ...(token && { authorization: `Bearer ${token}` }) },
    body: JSON.stringify(body),
  });
  if (!response.ok) throw new Error(`${url}: ${response.status} ${await response.text()}`);
  return response.json();
}

if (!existsSync(app)) throw new Error("package the sandbox app first: task desktop:sandbox");
const library = await fetchLibrary();
await quit();
// Its Lumi, if it has one, runs on without the app.
succeeds(join(data, "lumi", "bin", "lumi"), "--home", join(data, "lumi"), "stop");
rmSync(data, { recursive: true, force: true });
while (succeeds("security", "delete-generic-password", "-s", id));

const origin = await open();
const { token } = await post(`${origin}/api/v1/auth/register/start`, account);
await post(`${origin}/api/v1/setup/primary-repository`, { name: "Sandbox", storage_strategy: "date" }, token);
await fillLibrary(origin, library);
// The app asked for the setup status before the seed.
await quit();
console.log(`${await open()}  ${account.username} (password: client/scripts/desktop-sandbox-account.mjs)`);
