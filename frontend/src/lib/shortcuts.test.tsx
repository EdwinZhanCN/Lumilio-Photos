import { expect, open, test } from "nsh/test";

test("a shortcut runs while its component lives and is listed", async () => {
  const app = await open("./shortcuts.fixture.tsx", { platform: "web" });
  await app.waitFor("text:Runs 0 bound panel.run");
  await app.keyboard.press("mod+k");
  await app.waitFor("text:Runs 1 bound panel.run");
  await app.press("label:Close panel");
  await app.waitFor("text:Runs 1 bound none");
  await app.keyboard.press("mod+k");
  expect(app.texts()).toContain("Runs 1 bound none");
});
