// The desktop app around the app, with a stand-in for the native crate that
// runs the Server. The tray and quitting are the system's: checked by hand.
import { expect, open, test } from "nsh/test";

const setup = (admin: boolean) => ({ body: { admin_initialized: admin, primary_repository_initialized: admin, runtime_state: "ready" } });
const routes = (origin: string) => ({
  [`GET ${origin}/api/v1/auth/browser-capabilities`]: { body: { insecure_transport: false, passkey_available: false } },
  [`GET ${origin}/api/v1/setup/status`]: setup(true),
  [`GET ${origin}/api/v1/auth/csrf`]: { status: 401, body: {} },
});

// Null in a browser (--target web): it runs no desktop app, so there is nothing
// to check there. The headless run checks every test here.
async function openDesktop(start: () => Promise<number>, network: NonNullable<Parameters<typeof open>[1]>["network"]) {
  try {
    return await open("./App.tsx", {
      platform: "macos",
      width: 1280,
      height: 800,
      network,
      modules: { "lumilio-desktop": { "LocalServer.start": start, "LocalServer.stop": async () => true } },
    });
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return null;
    throw error;
  }
}

test("the app opens on this computer's Server and names its address", async () => {
  const app = await openDesktop(async () => 6681, routes("http://localhost:6681"));
  if (!app) return;
  await app.waitFor("text:Enter your username to continue.");
  expect(app.texts()).toContain("This computer");
  expect(app.texts()).toContain("http://localhost:6681");
});

test("registration on the Server in use follows its switch", async () => {
  const origin = "http://localhost:6680";
  const registered: string[] = [];
  const network = (open: boolean) => ({
    ...routes(origin),
    [`GET ${origin}/api/v1/setup/status`]: { body: { ...setup(true).body, registration_open: open } },
    [`POST ${origin}/api/v1/auth/register/start`]: (request: { body?: string | null }) => {
      registered.push(request.body ?? "");
      return { status: 409, headers: { "content-type": "application/problem+json" }, body: { type: "about:blank", status: 409, instance: "urn:lumilio:problem:x" } };
    },
  });
  const closed = await openDesktop(async () => 6680, network(false));
  if (!closed) return;
  await closed.waitFor("text:Enter your username to continue.");
  expect(closed.count("label:Create an account")).toBe(0);

  const app = await openDesktop(async () => 6680, network(true));
  if (!app) return;
  await app.press("label:Create an account");
  await app.type("label:Admin username", "ana");
  await app.type("label:Password", "correct horse 1");
  await app.type("label:Confirm password", "correct horse 1");
  expect(app.texts()).toContain(origin);
  await app.press("label:Continue");
  await app.waitUntil(() => registered.length === 1);
  expect(registered).toEqual(['{"username":"ana","password":"correct horse 1"}']);
});

test("closing the window hides it", async () => {
  const app = await openDesktop(async () => 6680, routes("http://localhost:6680"));
  if (!app) return;
  await app.waitFor("text:Enter your username to continue.");
  // Named this way because the source gate reads a bare `window` as the browser's.
  const main = app["window"]("main");
  await main.pressClose();
  expect(main.state()).toMatchObject({ visible: false });
  expect(app.windowIds()).toContain("main");
});

test("a Server that does not start says why and can be tried again", async () => {
  let tries = 0;
  const app = await openDesktop(async () => {
    if (++tries === 1) throw new Error("no free port from 6680 to 6700");
    return 6680;
  }, routes("http://localhost:6680"));
  if (!app) return;
  await app.waitFor("text:The Server on this computer did not start");
  expect(app.texts().join(" ")).toContain("no free port from 6680 to 6700");
  await app.press("label:Retry");
  await app.waitFor("text:Enter your username to continue.");
});

test("another Server is checked before it is used", async () => {
  const app = await openDesktop(async () => 6680, { ...routes("http://localhost:6680"), "GET http://10.0.0.9:6680/api/v1/setup/status": { status: 404, body: {} } });
  if (!app) return;
  await app.waitFor("text:Enter your username to continue.");
  await app.press("label:Change Server");
  await app.type("label:Server address", "10.0.0.9:6680");
  await app.press("label:Connect");
  await app.waitFor("text:No Lumilio Server answered at http://10.0.0.9:6680.");
  await app.press("label:Back");
  await app.waitFor("text:Enter your username to continue.");
});
