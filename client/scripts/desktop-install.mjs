// Proves the Windows package (`task desktop:package`) on a computer that has
// none of the tools that built it: installs it, opens it, puts media into the
// library of the server it starts, kills it, opens it again and uninstalls it.
// Made for a CI runner: it is the released app, so its data and originals are
// where the user's would be.
//
//   node client/scripts/desktop-install.mjs <setup.exe> <arguments of desktop-media.mjs after the origin>...
import { execFileSync, spawn } from "node:child_process";
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { account } from "./desktop-sandbox-account.mjs";

const name = "Lumilio Photos";
const id = "photos.lumilio.app";
const installed = join(process.env.LOCALAPPDATA, "Programs", name);
const app = join(installed, `${name}.exe`);
const data = [process.env.LOCALAPPDATA, process.env.APPDATA].map((dir) => join(dir, id));
const originals = join(homedir(), "Pictures", name);

const [setup, ...media] = process.argv.slice(2);
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const powershell = (script) => execFileSync("powershell", ["-NoProfile", "-Command", script], { encoding: "utf8" }).trim();

async function until(what, seconds, check) {
  for (const end = Date.now() + seconds * 1000; Date.now() < end; await sleep(200)) {
    const value = await check();
    if (value) return value;
  }
  throw new Error(`timed out: ${what}`);
}

function must(what, value) {
  if (!value) throw new Error(`not so: ${what}`);
  console.log(`✓ ${what}`);
  return value;
}

/** How many processes run from where the app is installed. */
const running = () => Number(powershell(`@(Get-Process | Where-Object { $_.Path -like '${installed}\\*' }).Count`));
const manifest = () => data.map((dir) => join(dir, "server", "server.toml")).find((path) => existsSync(path));
const isReady = async (origin) => (await fetch(`${origin}/api/v1/health/ready`).catch(() => undefined))?.ok;

async function open() {
  spawn(app, { detached: true, stdio: "ignore" }).unref();
  return until("the app's server did not start", 120, async () => {
    const path = manifest();
    const listen = path && /^listen = "(127\.0\.0\.1:\d+)"$/m.exec(readFileSync(path, "utf8"))?.[1];
    return listen && (await isReady(`http://${listen}`)) ? `http://${listen}` : undefined;
  });
}

async function post(url, token, body) {
  const headers = { "content-type": "application/json", ...(token && { authorization: `Bearer ${token}` }) };
  const response = await fetch(url, { method: "POST", headers, body: JSON.stringify(body) });
  if (!response.ok) throw new Error(`${url}: ${response.status} ${await response.text()}`);
  return response.json();
}

/** How many assets the library has. */
async function count(origin) {
  const { token } = await post(`${origin}/api/v1/auth/login`, undefined, account);
  const { items } = await post(`${origin}/api/v1/assets/list`, token, { pagination: { limit: 100, offset: 0 } });
  return items.length;
}

execFileSync(setup, ["/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/CURRENTUSER"]);
must("it installs for this user without asking", existsSync(app) && existsSync(join(installed, "server", "bin", "lumilio-server.exe")));

let origin = must("it opens and starts its server", await open());
must("no window for the server opens", powershell("@(Get-Process lumilio-server | Where-Object { $_.MainWindowHandle -ne 0 }).Count") === "0");
const { token } = await post(`${origin}/api/v1/auth/register/start`, undefined, account);
await post(`${origin}/api/v1/setup/primary-repository`, token, { name: "Smoke", storage_strategy: "date" });
execFileSync(process.execPath, [join(dirname(fileURLToPath(import.meta.url)), "desktop-media.mjs"), origin, ...media], { stdio: "inherit" });
const before = await count(origin);

powershell(`Stop-Process -Force -Name '${name}'`);
await until("the server outlived the killed app", 5, () => running() === 0);
must("the server ends within 5 s of the app's death", !(await isReady(origin)));

origin = must("it opens again", await open());
must(`the library still has its ${before} files`, before > 0 && (await count(origin)) === before);

execFileSync(join(installed, "unins000.exe"), ["/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART"]);
await until("the uninstaller left the app", 60, () => running() === 0 && !existsSync(app));
must("nothing runs after it is uninstalled", !(await isReady(origin)));
must("its libraries are gone", !existsSync(join(installed, "server")));
must("the library and the originals stay", manifest() && readdirSync(originals).length > 0);
