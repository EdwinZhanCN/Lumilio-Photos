import { expect, open, test } from "nsh/test";

// Records styling facts for S13; each line prints what the engine resolved.
const fact = (name: string, value: unknown) => console.log(`FACT ${name} ${JSON.stringify(value)}`);
const row = (app: Awaited<ReturnType<typeof open>>) => {
  const a = app.layout("text:a");
  const b = app.layout("text:b");
  return a && b ? (a.y === b.y ? "row" : "column") : "missing";
};

test("styling facts, light, narrow and wide", async () => {
  const app = await open("./App.tsx", { width: 390, height: 844, platform: "web" });
  fact("container query @390", row(app));
  await app.setViewport(1200, 800);
  fact("container query @1200", row(app));
  fact("tint-text", app.spanStyle("text:tinted").color);
  fact("arb-value", app.layout("arb-value"));
  fact("arb-value-bg", app.viewStyle("arb-value")?.backgroundColor);
  fact("arb-var-bg", app.viewStyle("arb-var")?.backgroundColor);
  const x = app.layout("text:x");
  const y = app.layout("text:y");
  fact("token-gap", x && y ? y.x - (x.x + x.width) : null);
  fact("media-light", app.viewStyle("media")?.backgroundColor);
  fact("media-text-light", app.spanStyle("text:on media").color);
  fact("dark-variant-light", app.viewStyle("dark-variant")?.backgroundColor);
  expect(app.layout("arb-value")?.width).toBe(123);
});

test("styling facts, dark", async () => {
  const app = await open("./App.tsx", { colorScheme: "dark", platform: "web" });
  fact("media-dark", app.viewStyle("media")?.backgroundColor);
  fact("media-text-dark", app.spanStyle("text:on media").color);
  fact("tint-text-dark", app.spanStyle("text:tinted").color);
  fact("dark-variant-dark", app.viewStyle("dark-variant")?.backgroundColor);
});
