import { expect, open, test } from "nsh/test";

test("dragging the Level thumb changes the value and moves the thumb", async () => {
  const app = await open("./App.tsx", { platform: "web", width: 1400, height: 2200 });
  const slider = "label:Level";
  await app.waitFor(slider);
  const start = app.layout(slider)!;
  expect(start.clipped).toBe(false);
  await app.drag(slider, { x: 80 });
  await app.waitUntil(() => app.layout(slider)!.x > start.x);
  expect(app.texts()).not.toContain("State true false grid list list 40");
});
