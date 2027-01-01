import { expect, open, test } from "nsh/test";

test("every control has a role and a name", async () => {
  const app = await open("./App.tsx", { platform: "web", width: 1400, height: 1400 });
  for (const label of ["primary md", "danger sm", "link lg", "Settings md", "Name", "Password"]) {
    await app.waitFor(`label:${label}`);
  }
  await app.press("label:primary md");
  await app.press("label:ghost sm");
  expect(app.texts()).toContain("Pressed 2");
});

test("a disabled or pending button ignores presses", async () => {
  const app = await open("./App.tsx", { platform: "web", width: 1400, height: 1400 });
  await app.press("label:disabled md").catch(() => {});
  await app.press("label:pending md").catch(() => {});
  expect(app.texts()).not.toContain("Pressed 1");
});

test("a field error is shown, password toggles visibility, and inputs take text", async () => {
  const app = await open("./App.tsx", { platform: "web", width: 1400, height: 1400 });
  expect(app.texts()).toContain("Required");
  await app.type("label:Name", "Ada");
  await app.press("label:Show password");
  await app.waitFor("label:Hide password");
});

test("tokens follow the appearance, light and dark", async () => {
  const light = await open("./App.tsx", { platform: "web", colorScheme: "light" });
  const dark = await open("./App.tsx", { platform: "web", colorScheme: "dark" });
  expect(light.texts()).toContain("Light");
  expect(dark.texts()).toContain("Dark");
  expect(light.spanStyle("text:Pressed 0").color).not.toBe(dark.spanStyle("text:Pressed 0").color);
});

test("a toast shows, its action runs, and it can be dismissed", async () => {
  const app = await open("./App.tsx", { platform: "web", width: 1400, height: 1400 });
  await app.press("label:Show error toast");
  await app.waitFor("text:Upload failed");
  await app.press("label:Retry");
  expect(app.texts()).toContain("Pressed 1");
  // A dismissed toast animates out, then leaves.
  await app.waitFor("text:Upload failed", { state: "gone" });
  // A detail follows its signal while the toast shows.
  await app.press("label:Show progress toast");
  await app.waitFor("text:1 of 3");
  await app.press("label:Show error toast");
  await app.press("label:Retry");
  await app.waitFor("text:2 of 3");
  await app.waitFor("text:Upload failed", { state: "gone" });
  await app.press("label:Dismiss");
  await app.waitFor("text:2 of 3", { state: "gone" });
  await app.press("label:Show toast");
  await app.waitFor("text:3 photos moved");
  await app.press("label:Dismiss");
  await app.waitFor("text:3 photos moved", { state: "gone" });
});

test("controls change their values and disclosure expands", async () => {
  const app = await open("./App.tsx", { platform: "web", width: 1400, height: 1800 });
  await app.press("label:Include videos");
  await app.press("label:Show captions");
  // A tab is named with its count, as web/'s tab button reads ("List 4").
  await app.press("label:List 4");
  await app.waitFor("text:State true false grid list list 40");
  await app.press("label:Advanced storage details");
  await app.waitFor("text:Hidden until expanded.");
});

test("the select opens and picks an option", async () => {
  const app = await open("./App.tsx", { platform: "web", width: 1400, height: 1800 });
  await app.press("label:View");
  // The popup is not modal: its options come after the tabs' and toggles' texts.
  await app.press("text:List >> nth=2");
  await app.waitFor("text:State false true list grid list 40");
});

test("menus, dialogs and the confirm dialog", async () => {
  const app = await open("./App.tsx", { platform: "web", width: 1400, height: 2000 });
  await app.press("label:Actions");
  await app.press("label:Rename");
  await app.waitFor("text:Last rename");
  await app.press("label:Open dialog");
  await app.waitFor("text:Dialog body");
  await app.press("label:Done");
  await app.waitFor("text:Dialog body", { state: "gone" });
  await app.press("label:Delete album");
  await app.waitFor("text:Photos stay in their Repository.");
  await app.press("label:Delete");
  await app.waitFor("text:Last deleted");
});

test("a radio list picks one option, table renders rows, and alerts are announced by tone", async () => {
  const app = await open("./App.tsx", { platform: "web", width: 1400, height: 2200 });
  await app.press("label:Single folder");
  await app.waitFor("text:Strategy flat");
  await app.waitFor("text:Primary Repository");
  await app.waitFor("role:alert >> text:Storage recovery is required");
  await app.waitFor("role:status >> text:A note about this section.");
});

test("search and inline editing leave IME Enter to the candidate picker", async () => {
  const app = await open("./App.tsx", { platform: "web", width: 1400, height: 2200 });
  const search = "id:gallery-search";
  await app.type(search, "京");
  await app.compose(search, "du");
  await app.compose(search, "都");
  await app.keyboard.press("enter");
  expect(app.texts()).not.toContain("Search: 京都");
  await app.submit(search);
  await app.waitFor("text:Search: 京都");

  const title = "label:Album title";
  await app.press(title);
  await app.clear(title);
  await app.type(title, "旅");
  await app.compose(title, "xing");
  await app.compose(title, "行");
  await app.keyboard.press("enter");
  expect(app.texts()).toContain("Title Summer Trip 2026");
  await app.submit(title);
  await app.waitFor("text:Title 旅行");
});

test("labels draw in label type, upper case; links and a pressable row answer", async () => {
  const app = await open("./App.tsx", { platform: "web", width: 1400, height: 2600 });
  // DESIGN.md `label`: 11 px, drawn upper case (LabelText and every table head).
  await app.waitFor("text:SECTION EYEBROW");
  expect(app.spanStyle("text:SECTION EYEBROW").fontSize).toBe(11);
  await app.waitFor("text:TRACK");
  expect(app.spanStyle("text:TRACK").fontSize).toBe(11);
  await app.waitFor("text:DISC 2");
  await app.press("label:See all");
  await app.waitFor("text:Ledger see all");
  await app.press("label:Open storage");
  await app.waitFor("text:Ledger link");
  // The row's own control keeps its press; the rest of the row presses the row.
  await app.press("label:Like Kyoto");
  await app.waitFor("text:Ledger like");
  await app.press("label:Play Kyoto");
  await app.waitFor("text:Ledger row");
});

test("a confirmation waits, keeps its error inside, then closes", async () => {
  const app = await open("./App.tsx", { platform: "web", width: 1400, height: 2600 });
  await app.press("label:Remove Kyoto");
  await app.waitFor("text:One track.");
  await app.press("label:Remove Kyoto from the list");
  // Refused: the dialog stays, with the Problem inside it.
  await app.waitFor("role:alertdialog >> text:The Server refused.");
  await app.press("label:Remove Kyoto from the list");
  await app.waitFor("text:One track.", { state: "gone" });
  await app.waitFor("text:Ledger removed");
});
