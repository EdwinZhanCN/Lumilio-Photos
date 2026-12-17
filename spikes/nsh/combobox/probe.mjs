import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";
import { serve } from "../static.mjs";

const server = await serve(fileURLToPath(new URL("./.nsh/out/ComboboxProbe", import.meta.url)));
const browser = await chromium.launch({ executablePath: process.env.CHROME_PATH });
try {
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  const page = await browser.newPage();
  const errors = [];
  const requests = [];
  page.on("pageerror", (error) => errors.push(error.message));
  page.on("request", (request) => requests.push(new URL(request.url()).pathname));
  page.setDefaultTimeout(8000);
  try {
    await page.goto(`http://127.0.0.1:${server.address().port}/`);
    const open = page.getByRole("button", { name: "Open tags" });
    await open.waitFor();
    requests.length = 0;
    await open.click();
    await page.getByRole("combobox", { name: "Tags" }).click();
    await page.getByRole("option", { name: "Kyoto" }).click();
    await page.getByText("Selected kyoto", { exact: true }).filter({ visible: true }).first().waitFor();
    assert.deepEqual(errors, []);
    assert.ok(requests.some((path) => /^\/Picker\..*\.js$/.test(path)), "no lazy picker chunk loaded");
    assert.ok(requests.some((path) => /^\/nsh-combobox\..*\.wasm$/.test(path)), "no lazy Combobox wasm loaded");
    console.log("Packaged Combobox selected Kyoto", requests);
  } catch (error) {
    console.error(errors, requests, await page.locator("body").ariaSnapshot());
    throw error;
  }
} finally {
  await browser.close();
  server.close();
}
