// Proves the Windows package (`task desktop:package`) on this computer, which
// needs none of the tools that built it: installs it, opens it, puts photos and
// videos into the library of the server it starts, kills it, opens it again
// and uninstalls it. Made for a CI runner: it uses the released app's id, so
// its data and originals are where the user's would be.
//
//   node scripts/desktop-smoke.mjs <setup.exe> <media file>...
import { execFileSync, spawn } from "node:child_process";
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { homedir } from "node:os";
import { basename, join } from "node:path";

const name = "Lumilio Photos";
const id = "photos.lumilio.app";
const local = process.env.LOCALAPPDATA;
const installed = join(local, "Programs", name);
const app = join(installed, `${name}.exe`);
const data = [local, process.env.APPDATA].map((dir) => join(dir, id));
const originals = join(homedir(), "Pictures", name);
// The E2E seed's administrator (e2e/support/seed.ts).
const account = { username: "e2e-admin", password: "Lumilio-E2E-2026!" };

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
  if (!value) throw new Error(what);
  console.log(`✓ ${what}`);
  return value;
}

/** How many processes run from where the app is installed. */
const running = () => Number(powershell(`@(Get-Process | Where-Object { $_.Path -like '${installed}\\*' }).Count`));
const manifest = () => data.map((dir) => join(dir, "server", "server.toml")).find((path) => existsSync(path));
const listens = () => {
  const path = manifest();
  const address = path && /^listen = "(127\.0\.0\.1:\d+)"$/m.exec(readFileSync(path, "utf8"))?.[1];
  return address && `http://${address}`;
};
const ready = async (origin) => (await fetch(`${origin}/api/v1/health/ready`).catch(() => undefined))?.ok;

async function open() {
  spawn(app, { detached: true, stdio: "ignore" }).unref();
  return until("the app's server did not start", 120, async () => {
    const origin = listens();
    return origin && (await ready(origin)) ? origin : undefined;
  });
}

async function ask(url, token, init = {}) {
  const json = typeof init.body === "string" && { "content-type": "application/json" };
  const response = await fetch(url, { ...init, headers: { ...json, ...(token && { authorization: `Bearer ${token}` }) } });
  if (!response.ok) throw new Error(`${url}: ${response.status} ${await response.text()}`);
  return response;
}
const post = async (url, token, body) => (await ask(url, token, { method: "POST", body: JSON.stringify(body) })).json();

/** The library's assets by file name. */
async function assets(origin, token) {
  const { items } = await post(`${origin}/api/v1/assets/list`, token, { pagination: { limit: 100, offset: 0 } });
  return new Map(items.map(({ media_item: { primary_asset: asset } }) => [asset.original_filename, asset]));
}

/** Waits for a thumbnail of each of the media. */
async function seen(origin, token) {
  for (const file of media.map((path) => basename(path))) {
    await until(`${file} has no thumbnail`, 120, async () => {
      const asset = (await assets(origin, token)).get(file);
      const answer = asset && (await fetch(`${origin}/api/v1/assets/${asset.asset_id}/thumbnail?size=small`, { headers: { authorization: `Bearer ${token}` } }));
      return answer?.ok && (await answer.arrayBuffer()).byteLength > 0;
    });
    console.log(`✓ ${file} has a thumbnail`);
  }
}

execFileSync(setup, ["/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/CURRENTUSER"]);
must("it installs for this user without asking", existsSync(app) && existsSync(join(installed, "server", "bin", "lumilio-server.exe")));

let origin = must("it opens and starts its server", await open());
must("no window for the server opens", powershell("@(Get-Process lumilio-server | Where-Object { $_.MainWindowHandle -ne 0 }).Count") === "0");
const { token } = await post(`${origin}/api/v1/auth/register/start`, undefined, account);
await post(`${origin}/api/v1/setup/primary-repository`, token, { name: "Smoke", storage_strategy: "date" });
for (const path of media) {
  const form = new FormData();
  form.append("file", new Blob([readFileSync(path)]), basename(path));
  await ask(`${origin}/api/v1/assets`, token, { method: "POST", body: form });
}
await seen(origin, token);

powershell(`Stop-Process -Force -Name '${name}'`);
await until("the server outlived the killed app", 5, () => running() === 0);
must("the server ends within 5 s of the app's death", !(await ready(origin)));

origin = must("it opens again", await open());
const again = await post(`${origin}/api/v1/auth/login`, undefined, account);
must("the library is still there", (await assets(origin, again.token)).size === media.length);

execFileSync(join(installed, "unins000.exe"), ["/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART"]);
await until("the uninstaller left the app", 60, () => running() === 0 && !existsSync(app));
must("nothing runs after it is uninstalled", !(await ready(origin)));
must("its libraries are gone", !existsSync(join(installed, "server")));
must("the library and the originals stay", manifest() && readdirSync(originals).length > 0);
