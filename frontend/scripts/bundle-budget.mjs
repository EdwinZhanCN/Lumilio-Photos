// The packaged web build's first-screen budget and its split (design-parity
// plan, Guardrails B4; the counterpart of web/scripts/check-bundle-budget.ts).
//
//   node scripts/bundle-budget.mjs [OUT_DIR]   (default .nsh/out/Lumilio Photos)
//
// The first screen is what index.html loads before the app runs: the module
// it preloads, the files nsh fetches at start (the core runtime and app.js),
// and its scripts and styles. Screens the first one does not use load with
// import() (P8): their chunks and nsh side modules must stay out of it, so a
// static import of a heavy screen (Agent's rich text, Studio's shaders, the
// viewer) fails here rather than slowing every start.
import { readdir, readFile, stat } from "node:fs/promises";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const frontend = join(fileURLToPath(import.meta.url), "..", "..");
const out = process.argv[2] ?? join(frontend, ".nsh", "out", "Lumilio Photos");

/** Bytes, uncompressed. Raise a cap only with the reason in the same change. */
const BUDGET = {
  firstScreen: 5_900_000,
  appJs: 560_000,
  coreWasm: 5_000_000,
};
/** Chunks that must exist on their own (screens behind import()). */
const SPLIT = [/^Shell\.[0-9a-f]+\.js$/, /^AssetViewer\.[0-9a-f]+\.js$/];
/** Side modules the first screen must not fetch. */
const LATER = [
  /^nsh-shader\./,
  /^nsh-dock\./,
  /^nsh-menu\./,
  /^nsh-overlays\./,
  /^nsh-toast\./,
  /^nsh-text-view\./,
  /^nsh-math\./,
  /^nsh-plot\./,
  /^nsh-carousel\./,
  /^nsh-audio\./,
  /^Shell\./,
  /^AssetViewer\./,
];

const html = await readFile(join(out, "index.html"), "utf8");
const first = new Set();
for (const [, href] of html.matchAll(/<link rel="(?:modulepreload|stylesheet)" href="\/([^"]+)"/g)) first.add(href);
for (const [, src] of html.matchAll(/<script src="\/([^"]+)"/g)) first.add(src);
const fetched = /<script type="application\/json" id="nsh-fetch">(\[[^<]*\])<\/script>/.exec(html);
for (const path of fetched ? JSON.parse(fetched[1]) : []) first.add(path.replace(/^\//, ""));

// index.html URL-encodes paths (a pnpm store path's `+` is `%2B`).
const size = async (path) => (await stat(join(out, decodeURIComponent(path)))).size;
const problems = [];
let total = 0;
const rows = [];
for (const path of first) {
  const bytes = await size(path);
  total += bytes;
  rows.push(`  ${String(bytes).padStart(9)}  ${path}`);
  if (LATER.some((pattern) => pattern.test(path))) problems.push(`${path} is on the first screen: it belongs behind import() (P8)`);
  if (/^app\.[0-9a-f]+\.js$/.test(path) && bytes > BUDGET.appJs) problems.push(`${path} is ${bytes} B, over the ${BUDGET.appJs} B app budget`);
  if (/^nsh\.[0-9a-f]+\.wasm$/.test(path) && bytes > BUDGET.coreWasm) problems.push(`${path} is ${bytes} B, over the ${BUDGET.coreWasm} B core runtime budget`);
}
if (total > BUDGET.firstScreen) problems.push(`the first screen is ${total} B, over its ${BUDGET.firstScreen} B budget`);
const files = await readdir(out);
// The page barrel can pull the dock code into the core even when login
// only renders EntryColumn. In that case there is no preload to catch.
if (!files.some((name) => /^nsh-dock\.[0-9a-f]+\.wasm$/.test(name))) {
  problems.push("Settings SplitView must stay in the nsh-dock side module");
}
for (const pattern of SPLIT) if (!files.some((name) => pattern.test(name))) problems.push(`no chunk matches ${pattern}: a lazy screen was linked into another chunk`);

console.log(`first screen (${first.size} files, ${total} B of ${BUDGET.firstScreen} B):\n${rows.join("\n")}`);
if (problems.length) {
  console.error(problems.join("\n"));
  process.exit(1);
}
console.log("bundle budget and split hold");
