import { expect, open, test } from "nsh/test";

test("a thumbnail shows its slide and is the selected one; the host's index scrolls the track", async () => {
  const app = await open("./CarouselHost.tsx", { platform: "web", width: 480, height: 400 });
  await app.waitFor("text:Shown Harbor");
  expect(app.count("label:Members >> role:button")).toBe(4);
  // The slide shown sits in the track's viewport.
  const track = () => app.layout("label:2 of 4");
  await app.waitUntil(() => Math.abs((track()?.x ?? -1) - 0) < 1);
  await app.press("label:Members >> label:Canyon");
  await app.waitFor("text:Shown Canyon");
  await app.waitUntil(() => Math.abs((app.layout("label:4 of 4")?.x ?? -1) - 0) < 1);
  expect(app.accessibility("label:Members >> label:Canyon")?.selected).toBe(true);
});
