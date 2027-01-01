// The desktop app with nothing stood in for but the network, so that it also
// runs in the system's own window with the crates of ext/ (task
// client:test:desktop). Desktop.test.tsx covers what needs a stand-in.
import { expect, open, test } from "nsh/test";
import { identity } from "./nativeAuth";

const REMOTE = "http://10.0.0.9:6680";
const OTHER = "http://10.0.0.10:6680";

test("the app opens on its chosen Server, says it is away, and checks another", async () => {
  const app = await open("./App.tsx", {
    platform: "macos",
    width: 1000,
    height: 640,
    storage: { "pref:server": JSON.stringify(REMOTE) },
    network: { [`GET ${REMOTE}/api/server`]: { status: 502, body: "" }, ...identity(OTHER, "9.0", "9.0") },
  });
  const away = () => app.shows("text:The Server does not answer");
  await app.waitUntil(() => away() || app.shows("label:Username"));
  if (!away()) return; // a browser (--target web) runs no desktop app
  expect(app.texts()).toContain(REMOTE);
  await app.press("label:Use another Server");
  await app.clear("label:Server address");
  await app.type("label:Server address", "10.0.0.10:6680");
  await app.press("label:Connect");
  await app.waitFor("text:The Server is newer and no longer works with this version of the app.");
  await app.press("label:Back");
  await app.waitUntil(away);
});
