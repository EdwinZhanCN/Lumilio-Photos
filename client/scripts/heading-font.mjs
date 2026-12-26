// The Lumi look's heading font, assets/fonts/heading.woff2: Chiron GoRound TC
// cut to the characters the app's own headings use.
//
//   node client/scripts/heading-font.mjs --check    # fail if a heading has a character the font lacks
//   node client/scripts/heading-font.mjs <unpacked npm package @fontsource-variable/chiron-goround-tc 5.3>
//
// The second form cuts the font again and writes assets/fonts/heading-font.txt,
// the list of its characters. It needs Python 3 with fonttools and brotli
// (PYTHON names the interpreter), because the cut itself is the manual's
// (site/scripts/heading-font.py).
import { execFileSync } from "node:child_process";
import { readdir, readFile, writeFile } from "node:fs/promises";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";

const client = join(dirname(fileURLToPath(import.meta.url)), "..");
const fonts = join(client, "assets", "fonts");
const list = join(fonts, "heading-font.txt");

/** Headings whose key does not stand in the heading's own tag. `*` is one part of a key. */
const INDIRECT = [
  "app.name",
  "lumilio.dock.title",
  "assets.all.title",
  "assets.all.emptyTitle",
  "assets.trash.title",
  "assets.lifecycle.missing",
  "music.*.emptyTitle",
  "settings.nav.*",
  "collections.utilities.*.title",
  "collections.utilities.classifiers.*.title",
];

async function* sources(dir) {
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) yield* sources(path);
    else if (entry.name.endsWith(".tsx") && !/\.(?:test|fixture)\.tsx$/.test(entry.name)) yield path;
  }
}

/** `key` → its text in both languages. */
async function catalog() {
  const entries = new Map();
  for (const name of (await readdir(join(client, "locales"))).filter((name) => name.endsWith(".yml"))) {
    let key = null;
    for (const line of (await readFile(join(client, "locales", name), "utf8")).split("\n")) {
      const head = /^"([^"]+)":\s*$/.exec(line);
      const text = /^ {2}(?:en|zh): "(.*)"$/.exec(line);
      if (head) key = head[1];
      else if (text && key) entries.set(key, (entries.get(key) ?? "") + text[1].replace(/\\(.)/g, "$1"));
    }
  }
  return entries;
}

/** The source between an opening bracket and its match. */
function balanced(source, at) {
  let depth = 0;
  for (let i = at; i < source.length; i++) {
    if (source[i] === "{") depth++;
    else if (source[i] === "}" && --depth === 0) return source.slice(at, i + 1);
  }
  return "";
}

/** The keys the headings name in place: a page's title, an entry page's, an empty state's, a `<Heading>`'s words. */
async function headingKeys() {
  const keys = new Map();
  for (const root of ["app", "src"])
    for await (const path of sources(join(client, root))) {
      const source = await readFile(path, "utf8");
      const add = (text) => {
        for (const [, key] of text.matchAll(/\bt\("([^"]+)"/g)) keys.set(key, relative(client, path));
      };
      for (const { 0: tag, index } of source.matchAll(/<(?:PageHeader|EntryShell|EmptyState)\b/g)) {
        const title = source.slice(index + tag.length).search(/\btitle=\{/);
        if (title >= 0 && title < 400) add(balanced(source, index + tag.length + title + "title=".length));
      }
      for (const [, words] of source.matchAll(/<Heading\b[^>]*>([\s\S]*?)<\/Heading>/g)) add(words);
    }
  return keys;
}

const catalogue = await catalog();
const required = await headingKeys();
for (const pattern of INDIRECT) {
  const matches = [...catalogue.keys()].filter((key) => new RegExp(`^${pattern.replaceAll(".", "\\.").replaceAll("*", "[^.]+")}$`).test(key));
  if (matches.length === 0) throw new Error(`no key matches ${pattern}: update INDIRECT`);
  for (const key of matches) required.set(key, "scripts/heading-font.mjs");
}

if (process.argv.includes("--check")) {
  const have = new Set(await readFile(list, "utf8"));
  const problems = [];
  for (const [key, where] of required) {
    const missing = [...new Set(catalogue.get(key) ?? "")].filter((c) => !have.has(c));
    if (missing.length > 0) problems.push(`${where}: ${key} has ${missing.join("")}`);
  }
  if (problems.length > 0) {
    console.error(`${problems.join("\n")}\nThe heading font lacks these characters: cut it again (client/scripts/heading-font.mjs).`);
    process.exit(1);
  }
  console.log(`heading font: ${required.size} headings covered`);
} else {
  const source = process.argv[2];
  if (!source) throw new Error("name the unpacked @fontsource-variable/chiron-goround-tc 5.3 package");
  // Every title in the catalog, not only the headings', so that a reworded heading rarely needs a new cut.
  const texts = [...catalogue].filter(([key]) => required.has(key) || /title$/i.test(key)).map(([, text]) => text);
  const ascii = Array.from({ length: 0x7f - 0x20 }, (_, i) => String.fromCharCode(0x20 + i));
  const characters = [...new Set([...ascii, ..."’“”–—·…，。：？！、（）「」", ...texts.join("")])].sort().join("");
  const cut = `
import runpy, sys
from pathlib import Path
site = runpy.run_path(sys.argv[1])
site['cut'].__globals__['FONTS'] = Path(sys.argv[3])
site['cut'](Path(sys.argv[2]), set(sys.argv[4]), 'heading')
`;
  execFileSync(process.env.PYTHON ?? "python3", ["-c", cut, join(client, "..", "site", "scripts", "heading-font.py"), source, fonts, characters], { stdio: "inherit" });
  await writeFile(list, `${characters}\n`);
  console.log(`heading font: ${[...characters].length} characters`);
}
