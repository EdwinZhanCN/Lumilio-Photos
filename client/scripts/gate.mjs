// Frontend gates that nsh does not run itself (plan Phase 1 step 1).
//
//   node scripts/gate.mjs lint             contracts 3, 5 and 6 and the DESIGN.md rules over the sources
//   node scripts/gate.mjs strict -- CMD…   run CMD; fail on any `warn` line it prints
//                                          (nsh test and nsh package exit 0 on them, S13)
//
// Run from client/.
import { spawn } from "node:child_process";
import { readdir, readFile } from "node:fs/promises";
import { join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { stripVTControlCharacters } from "node:util";

const client = join(fileURLToPath(import.meta.url), "..", "..");

async function* files(dir) {
  for (const entry of await readdir(dir, { withFileTypes: true }).catch(() => [])) {
    if (["node_modules", ".nsh", "target"].includes(entry.name)) continue;
    const path = join(dir, entry.name);
    if (entry.isDirectory()) yield* files(path);
    else if (/\.(ts|tsx)$/.test(entry.name) && !entry.name.endsWith(".d.ts")) yield path;
  }
}

// Comments and strings may name what code must not use.
const code = (text) =>
  text
    .replace(/\/\*[\s\S]*?\*\//g, (m) => m.replace(/[^\n]/g, " "))
    .replace(/(^|[^:])\/\/.*$/gm, "$1")
    .replace(/(["'`])(?:\\.|(?!\1)[^\\\n])*\1/g, (m) => m[0] + " ".repeat(Math.max(0, m.length - 2)) + m[0]);

const banned = [
  [/\bIntl\.(PluralRules|Collator|DisplayNames|Segmenter|Locale)\b/, "Intl API missing on QuickJS (contract 5)"],
  [/\.localeCompare\([^)]*,/, "localeCompare with a locale (contract 5)"],
  [/\beval\s*\(|\bnew\s+Function\b/, "eval / new Function (contract 5)"],
  [/\b(window|document|navigator|localStorage|sessionStorage|XMLHttpRequest|EventSource|BroadcastChannel)\b/, "browser global outside host/ (contract 5)"],
  [/\bnew\s+Worker\b/, "Worker outside host/ (contract 5)"],
];
const featureRules = [
  [/from\s+["']nsh\/base["']/, "features import controls from lumilio-ui, not nsh/base (contract 6)"],
  [/\bhost\s*\.\s*(call|post|on)\b/, "features reach host APIs through src/platform ports (contract 6, D10)"],
  [/#[0-9a-fA-F]{3,8}\b|\brgba?\(/, "raw colour in a feature: use theme tokens (contract 6)"],
  [
    /\b(bg|text|border|ring|fill|stroke)-(red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose|slate|gray|zinc|neutral|stone)-\d{2,3}\b/,
    "palette class in a feature: use theme tokens (contract 6)",
  ],
];

// DESIGN.md rules (design-parity plan, Guardrails A2), ported from
// web/scripts/ui-gates.ts. Class names are strings: these read raw lines.
const designRules = [
  // Corner radii come from the theme's three steps (4 / 6 / 10 px) and full.
  [/\brounded-(?:xs|xl|2xl|3xl|\[)/, "off-token radius: use rounded-sm, -md, -lg, -full or -none (DESIGN.md)"],
  // Type sizes come from the theme's steps, never an arbitrary size.
  [/\btext-\[\d/, "arbitrary font size: use a theme type step (DESIGN.md)"],
];
const pageFlowRules = [
  // Shadows belong to floating surfaces, which lumilio-ui draws.
  [/\bshadow-(?:sm|md|lg|xl|2xl|inner)\b/, "a page-flow shadow: only lumilio-ui's floating surfaces cast one (DESIGN.md)"],
  // Facts are never joined in one string: SpecStrip, DefinitionList, a Row's cells, or a line each.
  [/·/, "facts joined with ·: use SpecStrip, DefinitionList, Row cells or one line each (DESIGN.md)"],
  [/packages\/ui\/src|lumilio-ui\/src\b/, "import lumilio-ui through its entries, not packages/ui/src internals"],
];
// Shared structure (design-parity plan, systemic classes 1, 3, 4): a feature
// draws tables, confirmations and checkboxes with lumilio-ui and the Ledger
// components, so their header type, alignment and states cannot drift.
const structureRules = [
  [/\brole=["{]?["']?(?:table|columnheader|row|cell|rowheader)\b/, "hand-rolled table role: use lumilio-ui/controls Table or the Ledger Group"],
  [/\brole=["{]?["']?alertdialog\b/, "hand-rolled alertdialog: use lumilio-ui/overlays ConfirmDialog"],
  [/\brole=["{]?["']?checkbox\b/, "hand-rolled checkbox: use lumilio-ui/controls Checkbox (or a Pressable toggle)"],
  [/marginBottom:\s*-1\b/, "a feature's own hairline hack: Group, HairlineList and Table own the dividers"],
];
// Every link answers hover, press and focus the same way (lumilio-ui Link).
const linkRule = [/<View\b[^>]*\brole=["{]?["']?link\b/, 'a bare <View role="link">: use lumilio-ui Link or TextLink (hover, pressed and focus states)'];
// The `label` type step has one owner (lumilio-ui LabelText / labelStyle).
const labelRule = [/token\(\s*["']text-label/, "the text-label token outside lumilio-ui: use LabelText (or labelStyle) so labels cannot drift"];
// Motion classes live in packages/ui/src/motion.ts so durations stay on theme
// tokens and every transition ships a `motion-reduce:` guard (idioms Phase 1).
const rawDurationRule = [/\bduration-(?:\d|\[)/, "raw duration-* class outside packages/ui/src/motion.ts: use lumilio-ui/motion"];
const transitionClassPattern = /\bclass(?:Name)?=[^>\n]*\btransition(?:-(?:all|colors|opacity|transform|shadow))?\b/;
const transitionLiteralPattern = /["'`](?:[^"'`]*\s)?transition(?:-(?:all|colors|opacity|transform|shadow))?(?:\s[^"'`]*)?["'`]/;

// Every <Text> in the app names its colour from the theme, so Dark never
// shows an unthemed default. A colour given as data (Studio's text layer,
// `style={{ color }}`) is the exception, and `partClass…ink` (lumilio-ui) is a
// theme colour under a name.
async function textColourRule() {
  const theme = JSON.parse(await readFile(join(client, "theme.json"), "utf8")).cssVars;
  const names = new Set([...Object.keys(theme.light ?? {}), ...Object.keys(theme.dark ?? {}), ...Object.keys(theme.theme ?? {}).filter((k) => !/^(radius|text-|motion|font)/.test(k))]);
  const escaped = [...names].sort((a, b) => b.length - a.length).map((n) => n.replace(/[-]/g, "\\-"));
  const colour = new RegExp(`(?<![\\w-])(?:[a-z-]+:)*text-(?:${escaped.join("|")})(?:/\\d+)?(?![\\w-])`);
  return (raw) => {
    const found = [];
    for (let at = raw.indexOf("<Text"); at !== -1; at = raw.indexOf("<Text", at + 5)) {
      if (!/[\s>]/.test(raw[at + 5] ?? "")) continue;
      let depth = 0;
      let quote = null;
      let end = at + 5;
      for (; end < raw.length; end++) {
        const c = raw[end];
        if (quote) {
          if (c === "\\") end++;
          else if (c === quote) quote = null;
        } else if (c === '"' || c === "'" || c === "`") quote = c;
        else if (c === "{") depth++;
        else if (c === "}") depth--;
        else if (c === ">" && depth === 0) break;
      }
      const tag = raw.slice(at, end + 1);
      if (!colour.test(tag) && !/\bcolor\s*:|\bpartClass[\w.[\]()]*\.ink\b/.test(tag)) found.push(at);
    }
    return found;
  };
}

// A routed page composes a Page Grammar or the Entry column (DESIGN.md §3, §8).
const GRAMMAR = /<(?:LedgerPage|TablePage|WorkbenchPage|AreaNavLayout|EntryColumn|EntryShell|AssetsPage)\b|<Section\b/;
// Copy budget (web/'s copy-budget gate): descriptions, hints and sentences
// stay short; `…disclosure` keys are exempt.
const COPY_BUDGET = { en: { short: 100, long: 160 }, zh: { short: 50, long: 80 } };

async function copyBudget(problems) {
  const dir = join(client, "locales");
  for (const name of await readdir(dir)) {
    if (!name.endsWith(".yml")) continue;
    let key = "";
    (await readFile(join(dir, name), "utf8")).split("\n").forEach((line, i) => {
      const head = /^"([^"]+)":/.exec(line);
      if (head) return void (key = head[1]);
      const value = /^ {2}(en|zh): "(.*)"$/.exec(line);
      if (!value || !key || /disclosure/i.test(key)) return;
      const short = /(?:description|hint|sentence)$/i.test(key.split(".").pop());
      const limit = COPY_BUDGET[value[1]][short ? "short" : "long"];
      const length = [...value[2].replace(/\\"/g, '"')].length;
      if (length > limit) problems.push(`locales/${name}:${i + 1}: ${key} (${value[1]}) is ${length} characters, over the ${limit} copy budget`);
    });
  }
}

// A look's theme file replaces theme.json whole, so a role it lacks would have no value.
async function themeRoles(problems) {
  const roles = (theme) => Object.entries(theme.cssVars).flatMap(([group, values]) => Object.keys(values).map((name) => `${group}.${name}`));
  const own = new Set(roles(JSON.parse(await readFile(join(client, "theme.json"), "utf8"))));
  for (const name of await readdir(join(client, "themes"))) {
    const look = new Set(roles(JSON.parse(await readFile(join(client, "themes", name), "utf8"))));
    for (const role of own) if (!look.has(role)) problems.push(`themes/${name}: ${role} is missing (theme.json has it)`);
    for (const role of look) if (!own.has(role)) problems.push(`themes/${name}: ${role} is not a role of theme.json`);
  }
}

// What the system offers to open with the desktop app (nsh.json) is what the
// app uploads.
async function fileTypes(problems) {
  const declared = JSON.parse(await readFile(join(client, "nsh.json"), "utf8")).fileTypes.flatMap((type) => type.extensions);
  const source = await readFile(join(client, "src/features/upload/model/accept-file-extensions.ts"), "utf8");
  const accepted = [...source.matchAll(/^export const supported\w+Extensions = \[([^\]]*)\]/gm)].flatMap(([, list]) => [...list.matchAll(/"\.(\w+)"/g)].map(([, extension]) => extension));
  if (declared.toSorted().join() !== accepted.toSorted().join()) problems.push("nsh.json: fileTypes and the upload's accept-file-extensions.ts differ");
}

async function lint() {
  const problems = [];
  await fileTypes(problems);
  const unthemedText = await textColourRule();
  const roots = ["app", "src", ...(await readdir(join(client, "packages"))).flatMap((p) => [join("packages", p, "src"), join("packages", p, "tests")])];
  for (const root of roots) {
    for await (const path of files(join(client, root))) {
      const rel = relative(client, path);
      const raw = await readFile(path, "utf8");
      // A generated file is checked through its generator, not as app code.
      if (raw.startsWith("// Generated by scripts/")) continue;
      const text = code(raw);
      const lines = text.split("\n");
      const rawLines = raw.split("\n");
      const contentColours = rawLines.slice(0, 6).some((line) => line.includes("content colours (contract 6)"));
      const lineOf = (index) => raw.slice(0, index).split("\n").length;
      const inUi = rel.startsWith("packages/ui/");
      // Read on the code, not its comments: naming a grammar in a comment is not composing it.
      if (rel.endsWith(".tsx") && rel.startsWith("src/features/") && /(?:Page|Section)\.tsx$/.test(rel) && !GRAMMAR.test(text))
        problems.push(`${rel}: a routed page composes LedgerPage, TablePage, WorkbenchPage, AreaNavLayout or EntryColumn (DESIGN.md)`);
      rawLines.forEach((line, i) => {
        if (/^\s*(?:\/\/|\*|\{\/\*)/.test(line)) return;
        for (const [pattern, why] of designRules) if (pattern.test(line)) problems.push(`${rel}:${i + 1}: ${why}`);
        if (rel !== "packages/ui/src/motion.ts") {
          if (rawDurationRule[0].test(line)) problems.push(`${rel}:${i + 1}: ${rawDurationRule[1]}`);
          if (rel.endsWith(".tsx") && (transitionClassPattern.test(line) || transitionLiteralPattern.test(line)) && !/\bmotion-reduce:/.test(line)) {
            problems.push(`${rel}:${i + 1}: transition class without motion-reduce: outside packages/ui/src/motion.ts (use lumilio-ui/motion)`);
          }
        }
        if (!inUi && rel.endsWith(".tsx")) for (const [pattern, why] of pageFlowRules) if (pattern.test(line)) problems.push(`${rel}:${i + 1}: ${why}`);
      });
      if (rel.endsWith(".tsx") && !inUi) {
        rawLines.forEach((line, i) => {
          if (/^\s*(?:\/\/|\*|\{\/\*)/.test(line)) return;
          if (rel.startsWith("src/features/")) for (const [pattern, why] of structureRules) if (pattern.test(line)) problems.push(`${rel}:${i + 1}: ${why}`);
          if (/^(?:app|src)\//.test(rel)) for (const [pattern, why] of [linkRule, labelRule]) if (pattern.test(line)) problems.push(`${rel}:${i + 1}: ${why}`);
        });
        if (/^(?:app|src)\//.test(rel) && !/\.(?:test|fixture)\.tsx$/.test(rel))
          for (const at of unthemedText(raw)) problems.push(`${rel}:${lineOf(at)}: <Text> without a theme colour class (text-fg, text-fg-muted, ...): Dark would show an unthemed default`);
      }
      if (rel.endsWith(".tsx")) {
        // A bounded container must scroll; `<View class="max-h-...">` clips or overflows (nsh coding guides).
        for (const match of raw.matchAll(/<View\b[^>]*\bmax-h-[^\s"'`>}]+/g)) problems.push(`${rel}:${lineOf(match.index)}: bounded <View> with max-h-*; use <Scroll> instead`);
        // Ternaries directly wrapping stateful subtrees remount them on every reactive read of the condition.
        for (const match of raw.matchAll(/[?:]\s*\(?\s*<(List|WebView|Shell)\b/g))
          problems.push(`${rel}:${lineOf(match.index)}: ternary directly wraps <${match[1]}>; use <If> with a coarse computed discriminator`);
      }
      lines.forEach((line, i) => {
        for (const [pattern, why] of banned) if (pattern.test(line)) problems.push(`${rel}:${i + 1}: ${why}`);
        // A component body runs once: a ternary on a signal returned from it
        // never changes (found three times: PinButton, ActivityLog, PlaceName).
        // Choose inside JSX instead: return <View>{cond() ? a : b}</View>.
        if (rel.endsWith(".tsx") && /^ {2}return (?!<)[^;]*\w\(\)[^;]*\?\s*(\(|null\b|<)/.test(line))
          problems.push(`${rel}:${i + 1}: a component's top-level ternary on a signal is not reactive; choose inside JSX`);
        if (rel.startsWith("src/features/")) {
          for (const [pattern, why] of featureRules) {
            // Colours that are image content (Studio's text drawn into the
            // photo), not UI, are declared in a file's first lines; only the
            // colour rule steps aside for that file.
            if (/colour/.test(why) && contentColours) continue;
            // Import specifiers and class names are strings: read those rules on the raw line.
            const subject = /colour|palette|nsh\/base/.test(why) ? rawLines[i] : line;
            if (pattern.test(subject)) problems.push(`${rel}:${i + 1}: ${why}`);
          }
        }
      });
    }
  }

  await themeRoles(problems);
  await copyBudget(problems);

  if (problems.length) {
    console.error(problems.join("\n"));
    console.error(`\n${problems.length} gate problem(s)`);
    process.exit(1);
  }
  console.log("client gates clean");
}

// Warnings strict() lets through. Each entry is an exact pattern for one
// upstream diagnostic that our code cannot silence; everything else stays an
// error.
//
// nsh-core 0.10.1 reports, in debug builds only, a signal written inside an
// effect or a component body (`warn_write`, nsh-core-0.10.1/src/reactive.rs
// 1815-1844). The hybrid Rust headless runner trips it inside nsh-base
// 0.10.1's own RadioGroup/Radio (roving.rs) and ToastStack/Toast
// (status_line.rs). The pin stays unpatched (owner decision 2026-12-16,
// docs/exec-plans/active/frontend-nsh-design-parity.md Phase 0.5). The
// diagnostic does not name the signal, so a write of our own would be masked
// too: app code keeps that rule by review (Phase 0.5 audit of effect() calls).
// TODO: delete this entry once an nsh release stops reporting inside
// nsh-base's RadioGroup and ToastStack.
const allowedWarnings = [/^warn a signal was written in (?:a component body|an effect): .*\(reported in debug builds only\)$/];

function strict(command) {
  if (!command.length) throw new Error("strict needs a command after --");
  const child = spawn(command[0], command.slice(1), { stdio: ["inherit", "pipe", "pipe"] });
  let warnings = 0;
  let allowed = 0;
  const inspect = (line) => {
    const plain = stripVTControlCharacters(line).trim();
    if (!/^warn(?:ing)?\b/i.test(plain)) return;
    if (allowedWarnings.some((pattern) => pattern.test(plain))) allowed++;
    else warnings++;
  };
  const watch = (stream, sink) => {
    let tail = "";
    stream.on("data", (chunk) => {
      sink.write(chunk);
      const lines = (tail + chunk).split("\n");
      tail = lines.pop();
      for (const line of lines) inspect(line);
    });
    stream.on("end", () => inspect(tail));
  };
  watch(child.stdout, process.stdout);
  watch(child.stderr, process.stderr);
  child.on("close", (status) => {
    if (allowed) console.error(`\n${allowed} allowlisted upstream warning(s) from ${command.join(" ")} (see allowedWarnings in gate.mjs)`);
    if (status !== 0) process.exit(status ?? 1);
    if (warnings) {
      console.error(`\n${warnings} warning(s) from ${command.join(" ")}: treated as errors`);
      process.exit(1);
    }
  });
}

const [mode, ...rest] = process.argv.slice(2);
if (mode === "lint") await lint();
else if (mode === "strict") strict(rest[0] === "--" ? rest.slice(1) : rest);
else {
  console.error("usage: gate.mjs lint | strict -- CMD...");
  process.exit(2);
}
