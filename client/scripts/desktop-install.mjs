// Proves the Windows package (`task desktop:package`) on a computer that has
// none of the tools that built it: installs it, opens it, puts media into the
// library of the server it starts, kills it, opens it again, has it find a Lumi
// node and uninstalls it.
// Made for a CI runner: it is the released app, so its data and originals are
// where the user's would be.
//
//   node client/scripts/desktop-install.mjs <setup.exe> <arguments of desktop-media.mjs after the origin>...
import { execFileSync, spawn } from "node:child_process";
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { createSocket } from "node:dgram";
import { homedir, networkInterfaces } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { account } from "./desktop-sandbox-account.mjs";

const name = "Lumilio Photos";
const installed = join(process.env.LOCALAPPDATA, "Programs", name);
const app = join(installed, `${name}.exe`);
const data = join(process.env.APPDATA, "photos.lumilio.app", "server");
const manifest = join(data, "server.toml");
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
/** Every file of a directory with its size. */
const files = (dir) =>
  readdirSync(dir, { recursive: true })
    .map((path) => join(dir, path))
    .filter((path) => statSync(path).isFile())
    .map((path) => `${path} ${statSync(path).size}`);
/** The windows of consoles; Windows Terminal may be the one that opens them. */
const consoles = () => Number(powershell("@(Get-Process WindowsTerminal, OpenConsole -ErrorAction SilentlyContinue).Count"));
const isReady = async (origin) => (await fetch(`${origin}/api/v1/health/ready`).catch(() => undefined))?.ok;

async function open() {
  spawn(app, { detached: true, stdio: "ignore" }).unref();
  return until("the app's server did not start", 120, async () => {
    const listen = existsSync(manifest) && /^listen = "(127\.0\.0\.1:\d+)"$/m.exec(readFileSync(manifest, "utf8"))?.[1];
    return listen && (await isReady(`http://${listen}`)) ? `http://${listen}` : undefined;
  });
}

async function post(url, token, body) {
  const headers = { "content-type": "application/json", ...(token && { authorization: `Bearer ${token}` }) };
  const response = await fetch(url, { method: "POST", headers, body: JSON.stringify(body) });
  if (!response.ok) throw new Error(`${url}: ${response.status} ${await response.text()}`);
  return response.json();
}

/** What a Lumi node that listens on `port` of this computer tells the local network (RFC 6762). */
function lumiNode(port) {
  const names = (...labels) => Buffer.concat([...labels.map((label) => Buffer.from([label.length, ...Buffer.from(label)])), Buffer.from([0])]);
  const service = names("_homenative", "_tcp", "local");
  const instance = names("smoke", "_homenative", "_tcp", "local");
  const host = names("smoke-node", "local");
  const record = (name, type, data) => {
    const head = Buffer.alloc(10);
    head.writeUInt16BE(type, 0);
    head.writeUInt16BE(1, 2);
    head.writeUInt32BE(120, 4);
    head.writeUInt16BE(data.length, 8);
    return Buffer.concat([name, head, data]);
  };
  const address = Object.values(networkInterfaces())
    .flat()
    .find(({ family, internal }) => family === "IPv4" && !internal).address;
  return Buffer.concat([
    // A response with four answers.
    Buffer.from([0, 0, 0x84, 0, 0, 0, 0, 4, 0, 0, 0, 0]),
    record(service, 12, instance),
    record(instance, 33, Buffer.concat([Buffer.from([0, 0, 0, 0, port >> 8, port & 255]), host])),
    record(instance, 16, names("v=1").subarray(0, -1)),
    record(host, 1, Buffer.from(address.split(".").map(Number))),
  ]);
}

/** Whether the app finds a Lumi node, which it writes down for its next run, and the server learns of it. */
async function findsLumi(origin) {
  const port = 50999;
  const { token } = await post(`${origin}/api/v1/auth/login`, undefined, account);
  const socket = createSocket({ type: "udp4", reuseAddr: true });
  await new Promise((resolve) => socket.bind(5353, resolve));
  try {
    return await until("the server was told of no Lumi node", 30, async () => {
      socket.send(lumiNode(port), 5353, "224.0.0.251");
      const response = await fetch(`${origin}/api/v1/admin/lumen/runtime`, { headers: { authorization: `Bearer ${token}` } });
      const written = join(data, "lumi-nodes.json");
      const found = existsSync(written) && readFileSync(written, "utf8").includes(`:${port}"`);
      return found && (await response.json()).nodes?.some(({ endpoint }) => endpoint.endsWith(`:${port}`));
    });
  } finally {
    socket.close();
  }
}

/** How many assets the library has. */
async function count(origin) {
  const { token } = await post(`${origin}/api/v1/auth/login`, undefined, account);
  const { items } = await post(`${origin}/api/v1/assets/list`, token, { pagination: { limit: 100, offset: 0 } });
  return items.length;
}

execFileSync(setup, ["/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/CURRENTUSER"]);
must("it installs for this user without asking", existsSync(app) && existsSync(join(installed, "lumilio-server", "bin", "lumilio-server.exe")));

const consolesBefore = consoles();
let origin = must("it opens and starts its server", await open());
must("no window for the server opens", powershell("@(Get-Process lumilio-server).MainWindowHandle -join ' '") === "0" && consoles() === consolesBefore);
const { token } = await post(`${origin}/api/v1/auth/register/start`, undefined, account);
await post(`${origin}/api/v1/setup/primary-repository`, token, { name: "Smoke", storage_strategy: "date" });
execFileSync(process.execPath, [join(dirname(fileURLToPath(import.meta.url)), "desktop-media.mjs"), origin, ...media], { stdio: "inherit" });
const before = await count(origin);

powershell(`Stop-Process -Force -Name '${name}'`);
await until("the server outlived the killed app", 5, () => running() === 0);
must("the server ends within 5 s of the app's death", !(await isReady(origin)));

origin = must("it opens again", await open());
must(`the library still has its ${before} files`, before > 0 && (await count(origin)) === before);

must("the app finds a Lumi node in the local network for its server", await findsLumi(origin));

// While it runs, as an app that shares its server does without a window.
const kept = files(originals);
execFileSync(join(installed, "unins000.exe"), ["/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART"]);
await until("the uninstaller left the app", 60, () => running() === 0 && !existsSync(app));
must("nothing runs after it is uninstalled", !(await isReady(origin)));
must("its libraries are gone", !existsSync(join(installed, "lumilio-server")));
must("the originals stay as they were", kept.length > before && files(originals).join() === kept.join());
must("the library stays", existsSync(join(data, "state", "library.sqlite3")));
