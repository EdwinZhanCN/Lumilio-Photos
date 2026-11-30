import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import { fileURLToPath } from "node:url";
import {
  analyzeFile,
  analyzeLocale,
  baselineGrowth,
  classifyClassToken,
  compareToBaseline,
  countFindings,
  normalizeClassToken,
  serializeBaseline,
  uiRuleIds,
  type UiFinding,
  type UiRuleId,
} from "./ui-gates.ts";

const fixtureRoot = fileURLToPath(new URL("./fixtures/ui-gates/", import.meta.url));

const read = (rule: string, name: string) => readFile(`${fixtureRoot}${rule}/${name}`, "utf8");
const ruleSet = (findings: UiFinding[]) => [...new Set(findings.map((finding) => finding.rule))];

// Each rule: the virtual src-relative path its fixtures are analysed as, and
// how many findings the failing fixture must produce.
const rules: Record<UiRuleId, { virtualPath: string; failCount: number; localeOnly?: boolean }> = {
  "ui-import-boundary": { virtualPath: "ui/button/Fixture.tsx", failCount: 4 },
  "ui-internal-import": { virtualPath: "features/demo/Fixture.tsx", failCount: 4 },
  "ui-gallery-import": { virtualPath: "features/demo/Fixture.tsx", failCount: 1 },
  "base-ui-import": { virtualPath: "features/demo/Fixture.tsx", failCount: 3 },
  "daisyui-class": { virtualPath: "features/demo/Fixture.tsx", failCount: 25 },
  "text-base-content-opacity": { virtualPath: "features/demo/Fixture.tsx", failCount: 3 },
  "arbitrary-font-size": { virtualPath: "features/demo/Fixture.tsx", failCount: 5 },
  "off-token-font-size": { virtualPath: "features/demo/Fixture.tsx", failCount: 8 },
  "arbitrary-radius": { virtualPath: "features/demo/Fixture.tsx", failCount: 4 },
  "off-token-radius": { virtualPath: "features/demo/Fixture.tsx", failCount: 10 },
  "off-token-shadow": { virtualPath: "features/demo/Fixture.tsx", failCount: 9 },
  "palette-colour": { virtualPath: "features/demo/Fixture.tsx", failCount: 16 },
  "native-dialog": { virtualPath: "features/demo/Fixture.tsx", failCount: 2 },
  "fact-separator": { virtualPath: "features/demo/Fixture.tsx", failCount: 10 },
  "transition-property-mismatch": { virtualPath: "ui/overlay/Fixture.tsx", failCount: 4 },
  "copy-budget": { virtualPath: "locales/en/translation.json", failCount: 2, localeOnly: true },
};

await test("every rule has a fixture entry", () => {
  assert.deepEqual(
    Object.keys(rules).sort((a, b) => a.localeCompare(b)),
    [...uiRuleIds].sort((a, b) => a.localeCompare(b)),
  );
});

for (const rule of uiRuleIds) {
  const { virtualPath, failCount, localeOnly } = rules[rule];
  if (localeOnly) continue;

  await test(`${rule}: failing fixture reports exactly this rule`, async () => {
    const findings = analyzeFile(virtualPath, await read(rule, "fail.tsx"));
    assert.deepEqual(ruleSet(findings), [rule], JSON.stringify(findings, null, 1));
    assert.equal(findings.length, failCount, JSON.stringify(findings, null, 1));
  });

  await test(`${rule}: passing fixture reports nothing`, async () => {
    const findings = analyzeFile(virtualPath, await read(rule, "pass.tsx"));
    assert.deepEqual(findings, []);
  });
}

await test("copy-budget: locale values over their slot's length", async () => {
  const failing = analyzeLocale(
    "locales/en/translation.json",
    await read("copy-budget", "fail.json"),
  );
  assert.deepEqual(ruleSet(failing), ["copy-budget"]);
  assert.equal(failing.length, rules["copy-budget"].failCount);
  assert.deepEqual(
    analyzeLocale("locales/en/translation.json", await read("copy-budget", "pass.json")),
    [],
  );
  // Chinese carries about twice the meaning per character, so its budget is half.
  const zh = analyzeLocale(
    "locales/zh/translation.json",
    JSON.stringify({
      a: {
        description:
          "这是一句刚好超过五十个字的说明文字，用来检查中文的预算是否只有英文的一半而不是同样的长度，再多写几个字确保超出",
      },
    }),
  );
  assert.deepEqual(ruleSet(zh), ["copy-budget"]);
});

await test("fact-separator: locale values", async () => {
  const failing = analyzeLocale(
    "locales/en/translation.json",
    await read("fact-separator", "fail.json"),
  );
  assert.deepEqual(
    failing.map((finding) => finding.key).sort((a, b) => String(a).localeCompare(String(b))),
    ["assets.summary", "bullet", "pipe"],
  );
  assert.deepEqual(ruleSet(failing), ["fact-separator"]);
  const passing = analyzeLocale(
    "locales/en/translation.json",
    await read("fact-separator", "pass.json"),
  );
  assert.deepEqual(passing, []);
});

await test("fact-separator applies inside src/ui but not in test files", () => {
  const source = `export const A = () => <span>a · b</span>;`;
  assert.deepEqual(ruleSet(analyzeFile("ui/display/A.tsx", source)), ["fact-separator"]);
  assert.deepEqual(analyzeFile("features/demo/A.test.tsx", source), []);
});

await test("class gates skip src/ui and test files", () => {
  const source = `export const A = () => <div className="btn rounded-xl text-sm" />;`;
  assert.deepEqual(analyzeFile("ui/button/A.tsx", source), []);
  assert.deepEqual(analyzeFile("features/demo/A.spec.tsx", source), []);
  assert.deepEqual(ruleSet(analyzeFile("components/A.tsx", source)).sort(), [
    "daisyui-class",
    "off-token-font-size",
    "off-token-radius",
  ]);
});

await test("<dialog> and Base UI are allowed inside src/ui", () => {
  const source = `import { Dialog } from "@base-ui/react/dialog";\nexport const A = () => <dialog />;`;
  assert.deepEqual(analyzeFile("ui/overlay/A.tsx", source), []);
});

await test("layering: gallery is importable from the router only", () => {
  const source = `import { Gallery } from "@lumilio/ui/gallery";\nexport const g = Gallery;`;
  assert.deepEqual(analyzeFile("app/router.tsx", source), []);
  assert.deepEqual(analyzeFile("app/router/index.tsx", source), []);
  assert.deepEqual(ruleSet(analyzeFile("app/App.tsx", source)), ["ui-gallery-import"]);
});

await test("layering: src/ui tests may use test tooling and the public alias", () => {
  const source = [
    `import { page } from "vitest/browser";`,
    `import { render } from "vitest-browser-react";`,
    `import { describe } from "vitest";`,
    `import { Button } from "@lumilio/ui";`,
    `import { local } from "./local";`,
  ].join("\n");
  assert.deepEqual(analyzeFile("ui/button/Button.test.tsx", source), []);
  assert.deepEqual(ruleSet(analyzeFile("ui/button/Button.tsx", source)), ["ui-import-boundary"]);
});

await test("layering: relative path into src/ui and base-ui from tests", () => {
  assert.deepEqual(ruleSet(analyzeFile("components/A.tsx", `import { x } from "../ui/cx";`)), [
    "ui-internal-import",
  ]);
  assert.deepEqual(
    ruleSet(analyzeFile("features/a/A.test.tsx", `import { x } from "@base-ui/react/menu";`)),
    ["base-ui-import"],
  );
  assert.deepEqual(
    analyzeFile(
      "components/A.tsx",
      `import { Button } from "@lumilio/ui";\nimport { lib } from "@/lib/x";\nimport { Icon } from "lucide-react";`,
    ),
    [],
  );
});

await test("normalizeClassToken strips variants and important markers", () => {
  assert.equal(normalizeClassToken("hover:bg-base-200"), "bg-base-200");
  assert.equal(normalizeClassToken("md:!text-sm"), "text-sm");
  assert.equal(normalizeClassToken("text-sm!"), "text-sm");
  assert.equal(normalizeClassToken("data-[state=open]:bg-hover"), "bg-hover");
  assert.equal(normalizeClassToken("[&_svg]:size-4"), "size-4");
  assert.equal(normalizeClassToken("group-hover:aria-[sort=asc]:rounded-xl"), "rounded-xl");
  assert.equal(normalizeClassToken("[mask-type:alpha]"), "[mask-type:alpha]");
});

await test("classifyClassToken: Tailwind utilities that look like daisyUI names stay clean", () => {
  for (const token of [
    "table-auto",
    "table-fixed",
    "table-cell",
    "list-disc",
    "list-none",
    "list-inside",
    "filter-none",
    "select-none",
    "select-text",
    "select-all",
    "mask-none",
    "text-center",
    "rounded-md",
    "shadow-overlay",
    "text-body",
    "bg-bg-raised",
    "text-accent-text",
  ]) {
    assert.deepEqual(classifyClassToken(token), [], token);
  }
});

await test("classifyClassToken: daisyUI and token violations", () => {
  assert.deepEqual(classifyClassToken("text-base-content/60"), ["text-base-content-opacity"]);
  assert.deepEqual(classifyClassToken("text-base-content"), ["daisyui-class"]);
  assert.deepEqual(classifyClassToken("bg-base-200"), ["daisyui-class"]);
  assert.deepEqual(classifyClassToken("border-error/40"), ["daisyui-class"]);
  assert.deepEqual(classifyClassToken("table"), ["daisyui-class"]);
  assert.deepEqual(classifyClassToken("table-zebra"), ["daisyui-class"]);
  assert.deepEqual(classifyClassToken("select-sm"), ["daisyui-class"]);
  assert.deepEqual(classifyClassToken("text-[13px]"), ["arbitrary-font-size"]);
  assert.deepEqual(classifyClassToken("text-sm"), ["off-token-font-size"]);
  assert.deepEqual(classifyClassToken("rounded-[3px]"), ["arbitrary-radius"]);
  assert.deepEqual(classifyClassToken("rounded"), ["off-token-radius"]);
  assert.deepEqual(classifyClassToken("shadow-lg"), ["off-token-shadow"]);
  assert.deepEqual(classifyClassToken("shadow-red-500"), ["palette-colour"]);
  assert.deepEqual(classifyClassToken("bg-white/10"), ["palette-colour"]);
  assert.deepEqual(classifyClassToken("text-[#fff]"), ["palette-colour"]);
});

const finding = (rule: UiRuleId, file: string): UiFinding => ({
  rule,
  file,
  line: 1,
  col: 1,
  token: "x",
});

await test("baseline: equal counts pass, growth and stale entries fail", () => {
  const findings = [finding("daisyui-class", "a.tsx"), finding("daisyui-class", "a.tsx")];
  assert.deepEqual(compareToBaseline(findings, { "daisyui-class": { "a.tsx": 2 } }), []);

  const grown = compareToBaseline(findings, { "daisyui-class": { "a.tsx": 1 } });
  assert.match(grown[0], /2 found, baseline allows 1/);
  assert.equal(grown.length, 3, "summary plus each location");

  const newFile = compareToBaseline(findings, {});
  assert.match(newFile[0], /baseline allows 0/);

  const stale = compareToBaseline(findings, { "daisyui-class": { "a.tsx": 3, "gone.tsx": 1 } });
  assert.equal(stale.length, 2);
  assert.match(stale.join("\n"), /baseline lists 3 but only 2 found/);
  assert.match(stale.join("\n"), /gone\.tsx.*baseline lists 1 but only 0 found/);
});

await test("baseline: layering findings are never baselined", () => {
  const findings = [finding("base-ui-import", "a.tsx")];
  assert.deepEqual(countFindings(findings), {});
  assert.equal(compareToBaseline(findings, { "base-ui-import": { "a.tsx": 1 } }).length, 2);
});

await test("baseline: growth detection and stable serialization", () => {
  const current = countFindings([
    finding("off-token-shadow", "b.tsx"),
    finding("off-token-shadow", "a.tsx"),
  ]);
  assert.deepEqual(baselineGrowth(current, { "off-token-shadow": { "a.tsx": 1, "b.tsx": 1 } }), []);
  assert.equal(baselineGrowth(current, { "off-token-shadow": { "a.tsx": 1 } }).length, 1);
  assert.equal(baselineGrowth(current, {}).length, 2);
  const text = serializeBaseline(current);
  assert.ok(text.indexOf('"a.tsx"') < text.indexOf('"b.tsx"'));
  assert.ok(text.endsWith("\n"));
});
