import { expect, open, test } from "nsh/test";

test("scrub across 100k assets and return to the first day", async () => {
  const app = await open("./App.tsx");
  expect(app.texts()).toContain("0");
  await app.press("Jump 0.5");
  expect(app.texts()).toContain("50000");
  await app.press("Jump 1");
  expect(app.texts()).toContain("99999");
  await app.press("Jump 0");
  expect(app.texts()).toContain("0");
});
