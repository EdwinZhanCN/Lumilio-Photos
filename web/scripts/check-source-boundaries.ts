#!/usr/bin/env node

import { readdir, stat, writeFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
import ts from "typescript";
import {
  analyzeFile,
  analyzeLocale,
  baselineGrowth,
  baselineTotals,
  compareToBaseline,
  countFindings,
  formatFinding,
  isTestPath,
  readImports,
  serializeBaseline,
  uiAliasTargets,
  uiRuleIds,
  type CountMap,
  type UiFinding,
} from "./ui-gates.ts";

const srcRoot = fileURLToPath(new URL("../src/", import.meta.url));
const sourceExtensions = [".ts", ".tsx", ".mts", ".cts", ".js", ".jsx"];
const resolutionExtensions = [".d.ts", ...sourceExtensions];
const indexFiles = resolutionExtensions.map((extension) => `index${extension}`);
const lowerLayerRoots = new Set([
  "components",
  "config",
  "contexts",
  "hooks",
  "lib",
  "types",
  "workers",
]);

// Purpose-built feature entry points stay narrow. Everything else crosses a
// feature through `@/features/<feature>`.
const allowedFeatureEntries = new Set(["assets/map", "assets/picker"]);

const standardFeatureDirectories = new Set([
  "api",
  "components",
  "flows",
  "hooks",
  "model",
  "modules",
  "routes",
  "state",
  "utils",
]);
const standardFeatureRootFiles = new Set(["doc.md", "doc.ts", "index.ts", "types.ts"]);
const featureDirectoryExceptions = new Map([["assets", new Set(["map", "picker"])]]);

// Only the application entry point may enter app composition from the source
// root. The browser smoke fixture lives outside src and composes public feature
// APIs directly.
const appImportEntrypoints = new Set(["main.tsx"]);

// Storage identity is presentation-sensitive: feature UI consumes the
// Repositories-owned normalized model, never transport DTOs with raw `name`.
const storageTransportDtoPattern =
  /dto\.(?:StorageTargetDTO|StorageTargetsResponseDTO|StorageLocationViewDTO|StorageViewResponseDTO|RepositoryDTO|StorageDiagnosticDTO|StorageDiagnosticsResponseDTO)/;
const storageTransportAdapterFiles = new Set([
  "features/repositories/model/storageEntities.ts",
  "features/repositories/model/repositoryOptions.ts",
  "features/repositories/types.ts",
  "features/repositories/api/useStorageView.ts",
  "features/repositories/flows/storage-panel/storageViewModel.ts",
]);
const storagePresentationQueryPattern =
  /\$api\.useQuery\s*\(\s*["']get["']\s*,\s*["']\/api\/v1\/(?:assets\/indexing\/repositories|storage\/view|storage\/diagnostics|storage\/targets)["']/;
const storagePresentationQueryFiles = new Set([
  "features/repositories/api/useRepositoryOptions.ts",
  "features/repositories/api/useStorageLocations.ts",
  "features/repositories/api/useStorageView.ts",
  "features/repositories/api/useStorageDiagnostics.ts",
]);

// Structured failures stay structured: lib/http-commons/problem parses every
// Problem, and features localize it only at the presentation boundary. A
// private legacy parser, an Error authored from a status code, a dynamic
// apiErrors key, or a feature-owned Problem normalizer is a second parser.
const problemCatalogFile = "lib/http-commons/problem.ts";
const privateProblemHelper =
  /^(?:export\s+)?(?:function|const)\s+(?:normalize|parse|read)[A-Za-z0-9_]*(?:Problem|problem)/;

function problemBoundaryViolation(relative: string, line: string): boolean {
  if (
    /\.test\.tsx?$/.test(relative) ||
    relative.endsWith(".worker.ts") ||
    relative === problemCatalogFile
  ) {
    return false;
  }
  if (line.includes(`"error" in payload`) || line.includes(`"message" in payload`)) {
    return true;
  }
  if (
    line.includes("failed with status ${response.status}") ||
    line.includes("failed with ${response.status}")
  ) {
    return true;
  }
  if (
    line.includes("apiErrors") &&
    (line.includes("${") || line.includes(".replace(") || line.includes("+"))
  ) {
    return true;
  }
  return privateProblemHelper.test(line.trim());
}

// Candidates suggest folders. Their risks, and the acknowledgement of those
// risks, come from the open_repository review of the exact folder; the native
// task's storage_risk decision carries its own reviewed codes.
function candidateRiskViolation(relative: string, line: string): boolean {
  if (!relative.startsWith("features/") || /\.(?:test|spec)\./.test(relative)) {
    return false;
  }
  if (relative.endsWith("NativeHostActionModal.tsx")) {
    return false;
  }
  return (
    line.includes("risk_warnings") ||
    line.includes("risk_confirmation") ||
    line.includes("candidate.risk")
  );
}

function hasTranslation(catalog: Record<string, unknown>, dottedKey: string): boolean {
  const parts = dottedKey.split(".");
  let current: Record<string, unknown> = catalog;
  for (const part of parts.slice(0, -1)) {
    const next = current[part];
    if (typeof next !== "object" || next === null) {
      return false;
    }
    current = next as Record<string, unknown>;
  }
  const leaf = parts[parts.length - 1];
  return Object.entries(current).some(
    ([key, value]) =>
      (key === leaf || key.startsWith(`${leaf}_`)) &&
      typeof value === "string" &&
      value.trim() !== "",
  );
}

// Worker entry points are lower-layer files but may register specific
// feature-owned, worker-safe runners. Keep this list exact and review additions.
const allowedLowerLayerFeatureImports = new Map([
  [
    "workers/tool.worker.ts",
    new Set([
      "@/features/studio/modules/tools/border/borderRunner",
      "@/features/studio/modules/tools/types",
    ]),
  ],
]);

type Graph = Map<string, Set<string>>;

function toPosix(value: string): string {
  return value.split(path.sep).join("/");
}

function relativeToSrc(filename: string): string {
  return toPosix(path.relative(srcRoot, filename));
}

function shouldCheckFile(filename: string): boolean {
  const relative = relativeToSrc(filename);
  return (
    sourceExtensions.includes(path.extname(filename)) &&
    !/(^|\/)doc\.ts$/.test(relative) &&
    !relative.startsWith("wasm/") &&
    relative !== "vite-env.d.ts" &&
    relative !== "lib/http-commons/schema.d.ts"
  );
}

function isTestFile(filename: string): boolean {
  return /\.(?:test|spec)\.[cm]?[jt]sx?$/.test(relativeToSrc(filename));
}

async function collectSourceFiles(directory: string): Promise<string[]> {
  const entries = await readdir(directory, { withFileTypes: true });
  const files: string[] = [];

  for (const entry of entries) {
    const filename = path.join(directory, entry.name);
    if (entry.isDirectory()) {
      files.push(...(await collectSourceFiles(filename)));
    } else if (entry.isFile() && shouldCheckFile(filename)) {
      files.push(filename);
    }
  }

  return files;
}

async function checkFeatureRootShape(violations: string[]): Promise<void> {
  const featuresRoot = path.join(srcRoot, "features");
  const features = await readdir(featuresRoot, { withFileTypes: true });

  for (const feature of features) {
    if (!feature.isDirectory()) continue;

    const entries = await readdir(path.join(featuresRoot, feature.name), {
      withFileTypes: true,
    });
    const entryNames = new Set(entries.map((entry) => entry.name));
    const allowedDirectories = featureDirectoryExceptions.get(feature.name) ?? new Set<string>();

    for (const entry of entries) {
      if (
        entry.isDirectory() &&
        !standardFeatureDirectories.has(entry.name) &&
        !allowedDirectories.has(entry.name)
      ) {
        violations.push(`features/${feature.name}: non-standard root directory '${entry.name}'`);
      }

      if (entry.isFile() && !standardFeatureRootFiles.has(entry.name)) {
        violations.push(`features/${feature.name}: non-standard root file '${entry.name}'`);
      }
    }

    if (entryNames.has("doc.ts") !== entryNames.has("doc.md")) {
      violations.push(`features/${feature.name}: doc.ts and generated doc.md must exist together`);
    }
  }
}

function featureOf(filename: string): string | null {
  const parts = relativeToSrc(filename).split("/");
  return parts[0] === "features" && parts[1] ? parts[1] : null;
}

function rootLayerOf(filename: string): string {
  return relativeToSrc(filename).split("/")[0] ?? "";
}

function isAllowedLowerLayerFeatureImport(importerRelative: string, specifier: string): boolean {
  return allowedLowerLayerFeatureImports.get(importerRelative)?.has(specifier) ?? false;
}

async function isFile(filename: string): Promise<boolean> {
  try {
    return (await stat(filename)).isFile();
  } catch {
    return false;
  }
}

async function resolveInternalImport(
  importer: string,
  specifier: string,
): Promise<string | null | undefined> {
  let candidate: string;
  const aliasTarget = uiAliasTargets.get(specifier);
  if (aliasTarget) {
    candidate = path.join(srcRoot, aliasTarget);
  } else if (specifier.startsWith("@/")) {
    candidate = path.join(srcRoot, specifier.slice(2));
  } else if (specifier.startsWith(".")) {
    candidate = path.resolve(path.dirname(importer), specifier);
  } else {
    return null;
  }

  if (await isFile(candidate)) return candidate;

  const hasSourceExtension = resolutionExtensions.some((extension) =>
    candidate.endsWith(extension),
  );
  if (!hasSourceExtension) {
    for (const extension of resolutionExtensions) {
      const filename = `${candidate}${extension}`;
      if (await isFile(filename)) return filename;
    }
  }

  for (const indexFile of indexFiles) {
    const filename = path.join(candidate, indexFile);
    if (await isFile(filename)) return filename;
  }

  return undefined;
}

function isPublicFeatureImport(specifier: string, feature: string): boolean {
  if (specifier === `@/features/${feature}`) return true;
  const featureEntry = specifier.slice("@/features/".length);
  return allowedFeatureEntries.has(featureEntry);
}

function stronglyConnectedComponents(graph: Graph): string[][] {
  let index = 0;
  const indices = new Map<string, number>();
  const lowLinks = new Map<string, number>();
  const stack: string[] = [];
  const onStack = new Set<string>();
  const components: string[][] = [];

  function connect(node: string): void {
    indices.set(node, index);
    lowLinks.set(node, index);
    index += 1;
    stack.push(node);
    onStack.add(node);

    for (const neighbor of graph.get(node) ?? []) {
      if (!indices.has(neighbor)) {
        connect(neighbor);
        lowLinks.set(node, Math.min(lowLinks.get(node)!, lowLinks.get(neighbor)!));
      } else if (onStack.has(neighbor)) {
        lowLinks.set(node, Math.min(lowLinks.get(node)!, indices.get(neighbor)!));
      }
    }

    if (lowLinks.get(node) !== indices.get(node)) return;

    const component: string[] = [];
    do {
      const member = stack.pop();
      if (member === undefined) throw new Error("Tarjan stack underflow");
      onStack.delete(member);
      component.push(member);
      if (member === node) break;
    } while (stack.length > 0);
    components.push(component);
  }

  for (const node of graph.keys()) {
    if (!indices.has(node)) connect(node);
  }

  return components;
}

const files = await collectSourceFiles(srcRoot);
const runtimeFiles = files.filter((filename) => !isTestFile(filename));
const runtimeFileSet = new Set(runtimeFiles.map((filename) => path.resolve(filename)));
const graph: Graph = new Map(
  runtimeFiles.map((filename): [string, Set<string>] => [
    path.resolve(filename),
    new Set<string>(),
  ]),
);
const featureNames = new Set(
  runtimeFiles.map(featureOf).filter((feature): feature is string => Boolean(feature)),
);
const featureGraph: Graph = new Map(
  [...featureNames].map((feature): [string, Set<string>] => [feature, new Set<string>()]),
);
const violations: string[] = [];
const uiFindings: UiFinding[] = [];
let internalRuntimeEdges = 0;

await checkFeatureRootShape(violations);

for (const filename of files) {
  const sourceText = ts.sys.readFile(filename) ?? "";
  const importer = path.resolve(filename);
  const importerRelative = relativeToSrc(importer);
  const importerFeature = featureOf(importer);
  const importerRoot = rootLayerOf(importer);
  const importerIsTest = isTestFile(importer);
  const importerParts = importerRelative.split("/");
  const featureSection = importerFeature ? importerParts[2] : null;
  const isFlowLocalState = featureSection === "flows" && importerParts.length >= 5;
  const basename = path.basename(importerRelative);

  uiFindings.push(...analyzeFile(importerRelative, sourceText));

  sourceText.split("\n").forEach((line, index) => {
    if (problemBoundaryViolation(importerRelative, line)) {
      violations.push(
        `${importerRelative}:${index + 1}: Problem failures are parsed by ${problemCatalogFile} and localized at the presentation boundary`,
      );
    }
    if (candidateRiskViolation(importerRelative, line)) {
      violations.push(
        `${importerRelative}:${index + 1}: create risks come from the open_repository assessment, never a candidate`,
      );
    }
  });

  if (
    storageTransportDtoPattern.test(sourceText) &&
    !storageTransportAdapterFiles.has(importerRelative) &&
    // A spec types the transport payload it mocks at the HTTP boundary.
    !isTestPath(importerRelative)
  ) {
    violations.push(
      `${importerRelative}: storage transport DTOs must be normalized by the Repositories presentation model`,
    );
  }

  if (
    storagePresentationQueryPattern.test(sourceText) &&
    !storagePresentationQueryFiles.has(importerRelative)
  ) {
    violations.push(
      `${importerRelative}: storage presentation queries must use the Repositories API adapters`,
    );
  }

  if (
    importerFeature &&
    featureSection !== "state" &&
    !isFlowLocalState &&
    /(?:Provider|Store|store|Reducer|reducer|Context|context)\.[cm]?[jt]sx?$/.test(basename)
  ) {
    violations.push(
      `${importerRelative}: shared feature state belongs in state/; flow-local state must stay under flows/<flow>/`,
    );
  }

  if (
    importerFeature &&
    !importerIsTest &&
    featureSection !== "state" &&
    /\b(?:localStorage|sessionStorage)\b/.test(sourceText)
  ) {
    violations.push(
      `${importerRelative}: persisted feature state belongs in the feature state directory`,
    );
  }

  if (
    importerFeature &&
    featureSection === "hooks" &&
    /\$api\.use(?:Infinite)?Query\s*\(/.test(sourceText)
  ) {
    violations.push(
      `${importerRelative}: server-state query definitions belong in the feature api directory`,
    );
  }

  if (
    importerFeature === "assets" &&
    featureSection === "model" &&
    !importerIsTest &&
    /from\s+["'](?:react|@tanstack\/react-query)(?:\/[^"']*)?["']/.test(sourceText)
  ) {
    violations.push(`${importerRelative}: the Assets model layer must remain React-free`);
  }

  for (const imported of readImports(filename, sourceText)) {
    const { specifier, typeOnly } = imported;
    if (
      !specifier.startsWith("@/") &&
      !specifier.startsWith(".") &&
      !uiAliasTargets.has(specifier)
    ) {
      continue;
    }

    const resolved = await resolveInternalImport(importer, specifier);
    if (resolved === undefined) {
      violations.push(`${importerRelative}: unresolved internal import '${specifier}'`);
      continue;
    }
    if (resolved === null) continue;

    const resolvedAbsolute = path.resolve(resolved);
    const importedFeature = featureOf(resolvedAbsolute);
    const importedRoot = rootLayerOf(resolvedAbsolute);
    const importedRelative = relativeToSrc(resolvedAbsolute);
    const importedFeatureSection = importedRelative.split("/")[2] ?? null;

    if (importerFeature === "assets" && importedFeature === "assets") {
      const importsRootTypes = importedRelative === "features/assets/types.ts" && typeOnly;
      if (featureSection === "model" && importedFeatureSection !== "model" && !importsRootTypes) {
        violations.push(
          `${importerRelative}: Assets model may only depend on model/ and type-only root contracts`,
        );
      }
      if (
        featureSection === "api" &&
        ["components", "flows", "routes", "state"].includes(importedFeatureSection)
      ) {
        violations.push(
          `${importerRelative}: Assets api cannot depend on UI or client-state layers`,
        );
      }
      if (
        featureSection === "state" &&
        ["api", "components", "flows", "routes"].includes(importedFeatureSection)
      ) {
        violations.push(
          `${importerRelative}: Assets feature-wide state cannot depend on API or UI flows`,
        );
      }
    }

    if (
      importedRoot === "app" &&
      importerRoot !== "app" &&
      !appImportEntrypoints.has(importerRelative)
    ) {
      violations.push(`${importerRelative}: only composition entry points may depend on app`);
    }

    if (!importerIsTest && isTestFile(resolvedAbsolute)) {
      violations.push(
        `${importerRelative}: runtime source cannot import test module '${specifier}'`,
      );
    }

    if (specifier.startsWith("@/features/") && importerFeature === importedFeature) {
      violations.push(
        `${importerRelative}: use a relative import inside feature '${importerFeature}' (${specifier})`,
      );
    }

    if (
      importerFeature &&
      importedFeature &&
      importerFeature !== importedFeature &&
      !isPublicFeatureImport(specifier, importedFeature)
    ) {
      violations.push(
        `${importerRelative}: cross feature '${importedFeature}' through its public entry (${specifier})`,
      );
    }

    if (
      lowerLayerRoots.has(importerRoot) &&
      importedFeature &&
      !isAllowedLowerLayerFeatureImport(importerRelative, specifier)
    ) {
      violations.push(
        `${importerRelative}: lower layer '${importerRoot}' cannot depend on feature '${importedFeature}'`,
      );
    }

    if (!importerIsTest && !typeOnly && runtimeFileSet.has(resolvedAbsolute)) {
      graph.get(importer)?.add(resolvedAbsolute);
      internalRuntimeEdges += 1;
    }

    if (
      !typeOnly &&
      !importerIsTest &&
      importerFeature &&
      importedFeature &&
      importerFeature !== importedFeature
    ) {
      featureGraph.get(importerFeature)?.add(importedFeature);
    }
  }
}

// Every apiErrors key the Problem catalog renders is translated in en and zh.
const problemCatalogSource = ts.sys.readFile(path.join(srcRoot, problemCatalogFile)) ?? "";
const apiErrorKeys = new Set(
  [...problemCatalogSource.matchAll(/t\(\s*["'](apiErrors\.[A-Za-z0-9_.]+)["']/g)].map(
    (match) => match[1],
  ),
);
if (apiErrorKeys.size === 0) {
  violations.push(`${problemCatalogFile}: no literal apiErrors translation keys`);
}
for (const locale of ["en", "zh"]) {
  const catalogFile = `locales/${locale}/translation.json`;
  const catalog = JSON.parse(ts.sys.readFile(path.join(srcRoot, catalogFile)) ?? "{}") as Record<
    string,
    unknown
  >;
  for (const key of apiErrorKeys) {
    if (!hasTranslation(catalog, key)) {
      violations.push(`${catalogFile}: Problem translation ${key} is missing`);
    }
  }
}

// UI-system gates (.agents/decisions/2026-11-30-ui-system.md): layering is a hard
// error; token and class rules are measured against a per-file baseline that
// can only shrink.
const uiBaselineFile = fileURLToPath(new URL("./ui-gates.baseline.json", import.meta.url));
for (const locale of ["en", "zh"]) {
  const catalogFile = `locales/${locale}/translation.json`;
  uiFindings.push(
    ...analyzeLocale(catalogFile, ts.sys.readFile(path.join(srcRoot, catalogFile)) ?? "{}"),
  );
}
let uiBaseline: CountMap = {};
try {
  uiBaseline = JSON.parse(ts.sys.readFile(uiBaselineFile) ?? "{}") as CountMap;
} catch {
  violations.push("scripts/ui-gates.baseline.json is not valid JSON");
}
// `--ui-report <src-relative path prefix>` lists every UI-gate finding under a
// path regardless of the baseline: the worklist for rebuilding one feature.
const uiReportIndex = process.argv.indexOf("--ui-report");
if (uiReportIndex !== -1) {
  const prefix = (process.argv[uiReportIndex + 1] ?? "").replace(/^(\.\/)?(web\/)?(src\/)?/, "");
  const matching = uiFindings.filter((finding) => finding.file.startsWith(prefix));
  for (const finding of matching) console.log(formatFinding(finding));
  console.log(`UI gate findings under "${prefix}": ${matching.length}`);
  process.exit(matching.length > 0 ? 1 : 0);
}

if (process.argv.includes("--update-ui-baseline")) {
  const current = countFindings(uiFindings);
  const growth = baselineGrowth(current, uiBaseline);
  if (growth.length > 0 && !process.argv.includes("--allow-baseline-growth")) {
    console.error("Refusing to raise the UI baseline (pass --allow-baseline-growth only once):");
    for (const entry of growth) console.error(`- ${entry}`);
    process.exit(1);
  }
  await writeFile(uiBaselineFile, serializeBaseline(current));
  uiBaseline = JSON.parse(serializeBaseline(current)) as CountMap;
}
violations.push(...compareToBaseline(uiFindings, uiBaseline));

const cycles = stronglyConnectedComponents(graph)
  .filter((component) => component.length > 1 || graph.get(component[0])?.has(component[0]))
  .map((component) => component.map(relativeToSrc).sort());

for (const cycle of cycles) {
  violations.push(`runtime import cycle: ${cycle.join(" -> ")}`);
}

const featureCycles = stronglyConnectedComponents(featureGraph)
  .filter((component) => component.length > 1)
  .map((component) => component.sort());

for (const cycle of featureCycles) {
  violations.push(`feature dependency cycle: ${cycle.join(" -> ")}`);
}

if (violations.length > 0) {
  console.error(`Source boundary check failed (${violations.length} violations):`);
  for (const violation of violations.sort()) {
    console.error(`- ${violation}`);
  }
  process.exitCode = 1;
} else {
  console.log(
    `Source boundaries passed: ${runtimeFiles.length} runtime modules, ${files.length - runtimeFiles.length} test modules, ${internalRuntimeEdges} runtime edges, 0 cycles.`,
  );
  const totals = baselineTotals(uiBaseline);
  const baselined = Object.entries(totals)
    .map(([rule, total]) => `${rule} ${total}`)
    .join(", ");
  console.log(
    `UI gates passed: ${uiRuleIds.length} rules, baseline ${Object.values(totals).reduce((a, b) => a + b, 0)} (${baselined || "empty"}).`,
  );
}
