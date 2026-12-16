import { spawn } from "node:child_process";
import { createInterface } from "node:readline";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright";

const source = await readFile(new URL("../../web/src/app/router/routes.tsx", import.meta.url), "utf8");
const paths = [...source.matchAll(/path:\s*"([^"]+)"/g)].map(([, path]) =>
  (path.startsWith("/") ? path : "/settings/" + path).replace(/:[^/]+/g, "probe%2F42")
);
assert.equal(new Set(paths).size, 69);
const browser = await chromium.launch();
const server = spawn("bash", ["../router/serve.sh"], { stdio: ["pipe", "pipe", "inherit"] });
try {
  const lines = createInterface({ input: server.stdout });
  const { value: origin } = await lines[Symbol.asyncIterator]().next();
  assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+$/);
  const page = await browser.newPage();
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  page.on("console", (message) => {
    if (message.type() === "error") console.error(message.text());
  });
  async function check(path) {
    assert.equal(page.url(), origin + path);
    const modal = path.endsWith("?dialog=info");
    const info = page.getByText("Information for asset 42", { exact: true }).filter({ visible: true });
    await info.first().waitFor({ state: modal ? "visible" : "hidden", timeout: 5000 });
    await page.getByText("Route " + path.split("?")[0], { exact: true }).filter({ visible: true }).first().waitFor({ timeout: 5000 });
  }
  for (const path of paths) {
    const response = await page.goto(origin + path);
    assert.equal(response.status(), 200);
    assert.ok(await page.evaluate(() => crossOriginIsolated));
    await check(path);
  }
  console.log("Loaded", paths.length, "routes through RegisterSPA");
  const history = ["/assets", "/collections", "/music", "/settings", "/assets/42", "/assets/42?dialog=info"];
  for (const path of history) {
    await page.getByRole("button", { name: path, exact: true }).click();
    await page.waitForURL(origin + path);
    await check(path);
  }
  for (const path of history.slice(0, -1).reverse()) {
    await page.goBack();
    await check(path);
  }
  for (const path of history.slice(1)) {
    await page.goForward();
    await check(path);
  }
  await page.reload();
  await check(history.at(-1));
  assert.deepEqual(errors, []);
  console.log("History and reload passed");
} finally {
  server.stdin.end();
  await browser.close();
}
