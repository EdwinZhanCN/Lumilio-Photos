import { createServer } from "node:http";
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { serve } from "./static.mjs";

const server = await serve("../passkeys/.nsh/out/Passkeys");
const selected = createServer((request, response) => {
  response.setHeader("Access-Control-Allow-Origin", "http://localhost:" + server.address().port);
  response.end(request.url === "/probe" ? "selected origin" : "unexpected");
});
const browser = await chromium.launch();
try {
  await new Promise((ready) => server.listen(0, "127.0.0.1", ready));
  const page = await browser.newPage();
  page.on("pageerror", console.error);
  const session = await page.context().newCDPSession(page);
  await session.send("WebAuthn.enable");
  await session.send("WebAuthn.addVirtualAuthenticator", {
    options: {
      protocol: "ctap2",
      transport: "internal",
      hasResidentKey: true,
      hasUserVerification: true,
      isUserVerified: true,
      automaticPresenceSimulation: true,
    },
  });
  const events = [];
  session.on("WebAuthn.credentialAdded", () => events.push("registered"));
  session.on("WebAuthn.credentialAsserted", () => events.push("asserted"));
  await new Promise((ready) => selected.listen(0, "127.0.0.1", ready));
  const url = new URL("http://localhost:" + server.address().port);
  url.searchParams.set("server", "http://127.0.0.1:" + selected.address().port);
  await page.goto(url.href);
  await page.getByRole("button", { name: "Register" }).waitFor();
  console.log(await page.locator("input").evaluateAll((inputs) => inputs.map((el) => ({
    label: el.getAttribute("aria-label"), autocomplete: el.autocomplete, id: el.getAttribute("data-testid"),
  }))));
  assert.equal(await page.getByRole("heading", { name: "Passkeys", level: 1 }).count(), 1);
  const field = page.getByRole("textbox", { name: "Username" });
  await field.fill("probe");
  assert.equal(await field.inputValue(), "probe");
  console.log("testID matches", await page.getByTestId("username").count());
  for (const [name, expected] of [["Register", /^Registered active=true/], ["Sign in", /^Signed in active=true/]]) {
    await page.getByRole("button", { name, exact: true }).click();
    const label = page.getByText(expected).filter({ visible: true }).first();
    await label.waitFor({ timeout: 20000 }).catch(async (error) => {
      console.error(await page.locator("body").innerText());
      throw error;
    });
    console.log(await label.innerText());
  }
  assert.deepEqual(events, ["registered", "asserted"]);
  page.setDefaultTimeout(5000);
  console.log(await page.locator("body").ariaSnapshot());
  await page.getByText("Grants verified", { exact: true }).filter({ visible: true }).first().waitFor();
  await page.getByRole("combobox", { name: "Language" }).click();
  await page.getByRole("option", { name: "中文" }).click();
  await page.getByText("Language: zh", { exact: true }).filter({ visible: true }).first().waitFor();
  await page.getByRole("button", { name: "Register" }).hover();
  await page.getByText("Passkey: Register", { exact: true }).filter({ visible: true }).first().waitFor();
  console.log("Tooltip role matches", await page.getByRole("tooltip").count());
} finally {
  await browser.close();
  server.close();
  selected.close();
}
