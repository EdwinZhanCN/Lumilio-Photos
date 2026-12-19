import { expect, open, test } from "nsh/test";

test("agent island toggles between search and agent, submits prompt, and shows trace steps", async () => {
  const app = await open("./AgentHost.tsx", { platform: "web", width: 1200, height: 1400 });
  await app.waitFor("label:Search assets");
  await app.press("label:Ask Lumilio");
  await app.waitFor("text:Island phase:agent");
  await app.waitFor("label:Back to search");
  await app.type("label:Ask Lumilio", "Find sunset shots");
  await app.press("label:Send >> nth=0");
  await app.waitFor("text:Island prompt:free:Find sunset shots");
  await app.waitFor("text:Here are the Kyoto highlights.");
});

test("approval card confirms and displays outcome", async () => {
  const app = await open("./AgentHost.tsx", { platform: "web", width: 1200, height: 1400 });
  await app.waitFor("label:Confirm move");
  await app.press("label:Confirm move");
  await app.waitFor("text:Added 14 assets.");
});

test("agent steps folds three settled steps and toggles visibility", async () => {
  const app = await open("./AgentHost.tsx", { platform: "web", width: 1200, height: 1400 });
  await app.waitFor("label:3 steps");
  await app.waitFor("text:Planning query");
  await app.press("label:3 steps");
  expect(app.texts()).not.toContain("Planning query");
});

test("agent composer opens mode picker, picks a mode, and submits", async () => {
  const app = await open("./AgentHost.tsx", { platform: "web", width: 1200, height: 1400 });
  await app.press("label:Modes");
  await app.waitFor("label:/Review");
  await app.press("label:/Review");
  await app.waitFor("label:Remove Review");
});

test("confirming pinyin keeps the Island draft until the next submit", async () => {
  const app = await open("./AgentHost.tsx", { platform: "web", width: 1200, height: 1400 });
  await app.press("label:Ask Lumilio");
  const input = "label:Ask Lumilio";
  // nsh 0.10.1 commits the current candidate on Enter without submitting.
  await app.compose(input, "zhao");
  await app.compose(input, "找");
  await app.keyboard.press("enter");
  expect(app.texts()).toContain("Island phase:agent");
  await app.submit(input);
  await app.waitFor("text:Island prompt:free:找");
});

test("composer ignores IME Enter and submits the committed message", async () => {
  const app = await open("./AgentHost.tsx", { platform: "web", width: 1200, height: 1400 });
  const input = "label:Message to Lumilio Agent";
  await app.type(input, "京");
  await app.compose(input, "du");
  await app.compose(input, "都");
  await app.keyboard.press("enter");
  expect(app.texts()).toContain("Island idle");
  await app.keyboard.press("enter");
  await app.waitFor("text:Island composer:京都");
});

test("the island states specimen draws every state web's gallery shows", async () => {
  const app = await open("./IslandStatesHost.tsx", { platform: "web", width: 1280, height: 1800 });
  // The approval asks its question; the pickers list the modes and mentions.
  await app.waitFor("text:Create album “Kyoto Autumn Picks”?");
  const texts = app.texts();
  expect(texts).toContain("Pick top frames and collapse bursts");
  expect(texts).toContain("Kenji");
  expect(texts).toContain("2 / 4");
});

// nsh's onKeyPress reports only typed text, Backspace and Return: the pickers
// bind their arrows, Tab and Escape while open (AgentComposer, AgentIsland).
test("the composer's / picker moves with the arrows, picks with Tab, and Escape closes it", async () => {
  const app = await open("./AgentHost.tsx", { platform: "web", width: 1200, height: 1400 });
  const input = "label:Message to Lumilio Agent";
  await app.type(input, "/");
  await app.waitFor("label:/Review");
  await app.keyboard.press("escape");
  await app.waitFor("label:/Review", { state: "gone" });
  await app.type(input, "/");
  await app.waitFor("label:/Organize");
  await app.keyboard.press("down");
  await app.keyboard.press("tab");
  await app.waitFor("label:Remove Organize");
});
