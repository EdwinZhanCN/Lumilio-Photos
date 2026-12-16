import { open, test } from "nsh/test";

// Engine fact the app shell relies on (app/App.tsx renders Shell this way):
// a prop change reaches the child without re-running its body.
test("a prop from a signal updates the child without remounting it", async () => {
  const app = await open("./reactivity.fixture.tsx", { platform: "web" });
  await app.waitFor("text:Child /a bodies 1");
  await app.press("label:Navigate");
  await app.waitFor("text:Child /b bodies 1");
});
