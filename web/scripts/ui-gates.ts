// UI-system gates for the frontend source-boundary checker.
//
// Pure analysis: nothing here reads the file system, so the unit tests feed
// fixtures in under a virtual `src`-relative path. `check-source-boundaries.ts`
// walks `src`, calls `analyzeFile` / `analyzeLocale`, and applies the baseline.
//
// Paths are POSIX and relative to `web/src` (for example `features/x/y.tsx`).

import path from "node:path";
import ts from "typescript";

export const layeringRuleIds = [
  "ui-import-boundary",
  "ui-internal-import",
  "ui-gallery-import",
  "base-ui-import",
] as const;

export const contentRuleIds = [
  "daisyui-class",
  "text-base-content-opacity",
  "arbitrary-font-size",
  "off-token-font-size",
  "arbitrary-radius",
  "off-token-radius",
  "off-token-shadow",
  "palette-colour",
  "native-dialog",
  "fact-separator",
  "transition-property-mismatch",
  "copy-budget",
] as const;

export const uiRuleIds = [...layeringRuleIds, ...contentRuleIds] as const;
export type UiRuleId = (typeof uiRuleIds)[number];

// Layering rules are hard errors: they have no baseline and cannot be waived.
export const hardRuleIds: ReadonlySet<UiRuleId> = new Set(layeringRuleIds);

export type UiFinding = {
  rule: UiRuleId;
  file: string;
  line: number;
  col: number;
  token: string;
  message?: string;
  // Locale findings point at a translation key rather than a position.
  key?: string;
};

// ---------------------------------------------------------------------------
// Imports

export type ImportInfo = { specifier: string; typeOnly: boolean };

function importClauseIsTypeOnly(clause: ts.ImportClause | undefined): boolean {
  if (!clause) return false;
  if (clause.isTypeOnly) return true;
  if (clause.name) return false;
  const bindings = clause.namedBindings;
  return Boolean(
    bindings &&
    ts.isNamedImports(bindings) &&
    bindings.elements.length > 0 &&
    bindings.elements.every((element) => element.isTypeOnly),
  );
}

function exportClauseIsTypeOnly(node: ts.ExportDeclaration): boolean {
  if (node.isTypeOnly) return true;
  return Boolean(
    node.exportClause &&
    ts.isNamedExports(node.exportClause) &&
    node.exportClause.elements.length > 0 &&
    node.exportClause.elements.every((element) => element.isTypeOnly),
  );
}

export function parseSource(filename: string, sourceText: string): ts.SourceFile {
  return ts.createSourceFile(
    filename,
    sourceText,
    ts.ScriptTarget.Latest,
    true,
    filename.endsWith("x") ? ts.ScriptKind.TSX : ts.ScriptKind.TS,
  );
}

export function readImportsFrom(sourceFile: ts.SourceFile): ImportInfo[] {
  const imports: ImportInfo[] = [];
  function visit(node: ts.Node): void {
    if (ts.isImportDeclaration(node) && ts.isStringLiteral(node.moduleSpecifier)) {
      imports.push({
        specifier: node.moduleSpecifier.text,
        typeOnly: importClauseIsTypeOnly(node.importClause),
      });
    } else if (
      ts.isExportDeclaration(node) &&
      node.moduleSpecifier &&
      ts.isStringLiteral(node.moduleSpecifier)
    ) {
      imports.push({
        specifier: node.moduleSpecifier.text,
        typeOnly: exportClauseIsTypeOnly(node),
      });
    } else if (
      ts.isCallExpression(node) &&
      node.expression.kind === ts.SyntaxKind.ImportKeyword &&
      node.arguments.length === 1 &&
      ts.isStringLiteral(node.arguments[0])
    ) {
      imports.push({ specifier: node.arguments[0].text, typeOnly: false });
    }
    ts.forEachChild(node, visit);
  }
  visit(sourceFile);
  return imports;
}

export function readImports(filename: string, sourceText: string): ImportInfo[] {
  return readImportsFrom(parseSource(filename, sourceText));
}

// ---------------------------------------------------------------------------
// Layering

// `@lumilio/ui` is an alias, not a package: these are its targets under src.
export const uiAliasTargets: ReadonlyMap<string, string> = new Map([
  ["@lumilio/ui", "ui/index.ts"],
  ["@lumilio/ui/gallery", "ui/gallery/index.tsx"],
]);

// The project's test runner is vite-plus, which re-exports vitest.
const uiTestOnlyPackages = new Set(["vitest", "vitest-browser-react", "vite-plus/test"]);

export function isTestPath(relative: string): boolean {
  return /\.(?:test|spec)\.[cm]?[jt]sx?$/.test(relative);
}

function insideUi(relative: string): boolean {
  return relative === "ui" || relative.startsWith("ui/");
}

function isBaseUiSpecifier(specifier: string): boolean {
  return specifier === "@base-ui/react" || specifier.startsWith("@base-ui/react/");
}

// Lexical resolution of a specifier to a src-relative path; null when the
// specifier is external or escapes src.
export function resolveSrcRelative(importerRelative: string, specifier: string): string | null {
  const alias = uiAliasTargets.get(specifier);
  if (alias) return alias;
  if (specifier.startsWith("@/")) return path.posix.normalize(specifier.slice(2));
  if (specifier.startsWith(".")) {
    const resolved = path.posix.normalize(
      path.posix.join(path.posix.dirname(importerRelative), specifier),
    );
    return resolved.startsWith("..") ? null : resolved;
  }
  return null;
}

export type ImportViolation = { rule: UiRuleId; message: string };

export function importBoundaryViolations(
  importerRelative: string,
  specifier: string,
): ImportViolation[] {
  const isTest = isTestPath(importerRelative);

  if (insideUi(importerRelative)) {
    if (uiAliasTargets.has(specifier)) {
      return isTest
        ? []
        : [
            {
              rule: "ui-import-boundary",
              message: `src/ui imports itself through the alias '${specifier}'; use a relative path`,
            },
          ];
    }
    if (specifier.startsWith(".")) {
      const target = resolveSrcRelative(importerRelative, specifier);
      return target && insideUi(target)
        ? []
        : [
            {
              rule: "ui-import-boundary",
              message: `src/ui may not import outside src/ui ('${specifier}')`,
            },
          ];
    }
    if (specifier === "@/styles/App.css" && isTest) {
      // Browser Mode tests load the tokens the primitives are styled with.
      return [];
    }
    if (specifier.startsWith("@/")) {
      return [
        {
          rule: "ui-import-boundary",
          message: `src/ui may not import the rest of src ('${specifier}')`,
        },
      ];
    }
    const allowedPackage =
      specifier === "react" ||
      specifier.startsWith("react/") ||
      specifier === "react-dom" ||
      specifier.startsWith("react-dom/") ||
      isBaseUiSpecifier(specifier) ||
      specifier === "lucide-react" ||
      (isTest &&
        (uiTestOnlyPackages.has(specifier) ||
          specifier.startsWith("vitest/") ||
          specifier.startsWith("vitest-browser-react/") ||
          specifier.startsWith("vite-plus/test/")));
    return allowedPackage
      ? []
      : [
          {
            rule: "ui-import-boundary",
            message: `src/ui may import only react, react-dom, @base-ui/react, lucide-react and itself ('${specifier}')`,
          },
        ];
  }

  if (isBaseUiSpecifier(specifier)) {
    return [
      {
        rule: "base-ui-import",
        message: `'${specifier}' belongs to src/ui; use a primitive from @lumilio/ui`,
      },
    ];
  }
  if (specifier === "@lumilio/ui/gallery") {
    return /^app\/router(?:\.|\/)/.test(importerRelative)
      ? []
      : [
          {
            rule: "ui-gallery-import",
            message: "@lumilio/ui/gallery may be imported only from src/app/router",
          },
        ];
  }
  if (specifier === "@lumilio/ui") return [];
  if (specifier.startsWith("@lumilio/ui/")) {
    return [
      {
        rule: "ui-internal-import",
        message: `'${specifier}' is not a public entry; import from @lumilio/ui`,
      },
    ];
  }
  const target = resolveSrcRelative(importerRelative, specifier);
  if (target && insideUi(target)) {
    return [
      {
        rule: "ui-internal-import",
        message: `reach src/ui only through @lumilio/ui, not '${specifier}'`,
      },
    ];
  }
  return [];
}

// ---------------------------------------------------------------------------
// Class tokens

const variantPrefixOf = (token: string): string => {
  let depth = 0;
  let last = -1;
  for (let index = 0; index < token.length; index += 1) {
    const char = token[index];
    if (char === "[" || char === "(") depth += 1;
    else if (char === "]" || char === ")") depth -= 1;
    else if (char === ":" && depth === 0) last = index;
  }
  return token.slice(last + 1);
};

// Strip Tailwind variants (split on the last top-level colon) and the
// important modifier.
export function normalizeClassToken(token: string): string {
  return variantPrefixOf(token).replace(/^!/, "").replace(/!$/, "");
}

const colourPrefix =
  "(?:bg|text|border(?:-[xytrblse])?|ring|ring-offset|outline|fill|stroke|from|via|to|decoration|divide|placeholder|caret|accent|shadow)";
const opacitySuffix = "(?:\\/[\\w.%\\[\\]-]+)?";

const daisyColours =
  "(?:base-100|base-200|base-300|base-content|primary-content|primary|secondary-content|secondary|neutral-content|neutral|info-content|info|error-content|error|success-content|warning-content|accent-content)";
const daisyColourUtility = new RegExp(`^${colourPrefix}-${daisyColours}${opacitySuffix}$`);

const paletteColours =
  "(?:slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose)";
const paletteRemainder = new RegExp(
  `^(?:${paletteColours}-\\d{2,3}|white|black|\\[(?:color:)?(?:#|rgba?\\(|hsla?\\(|oklch\\(|oklab\\(|lab\\(|lch\\(|hwb\\(|color\\().*\\])${opacitySuffix}$`,
);
const colourUtilityPrefix = new RegExp(`^${colourPrefix}-(.+)$`);

const daisyExact = new Set([
  "btn",
  "modal",
  "badge",
  "card",
  "alert",
  "menu",
  "dropdown",
  "tabs",
  "tab",
  "input",
  "select",
  "textarea",
  "toggle",
  "checkbox",
  "radio",
  "range",
  "loading",
  "tooltip",
  "join",
  "join-item",
  "navbar",
  "drawer",
  "collapse",
  "table",
  "stat",
  "stats",
  "progress",
  "skeleton",
  "divider",
  "avatar",
  "indicator",
  "kbd",
  "link",
  "label",
  "floating-label",
  "fieldset",
  "steps",
  "step",
  "swap",
  "toast",
  "chat",
  "hero",
  "footer",
  "breadcrumbs",
  "carousel",
  "fab",
  "mask",
  "stack",
  "countdown",
  "diff",
  "dock",
  "filter",
  "filter-reset",
  "list",
  "list-row",
  "status",
  "timeline",
  "validator",
  "rating",
  "file-input",
  "glass",
]);

// Families whose `name-*` members are all daisyUI. Names that share a prefix
// with a Tailwind utility (table, list, select, mask, filter, tab, status,
// stack) are handled by explicit lists below.
const daisyFamily =
  /^(?:btn|modal|badge|card|alert|menu|dropdown|tabs|input|textarea|toggle|checkbox|radio|range|loading|tooltip|navbar|drawer|collapse|stats|stat|progress|divider|avatar|indicator|kbd|link|label|fieldset|step|steps|swap|toast|chat|hero|carousel|fab|skeleton|footer|breadcrumbs|join|diff|dock|timeline|validator|rating|countdown|file-input)-[a-z0-9-]+$/;
const daisyExplicit = [
  /^table-(?:zebra|pin-rows|pin-cols|xs|sm|md|lg|xl)$/,
  /^list-(?:row|col-grow|col-wrap)$/,
  /^select-(?!none$|text$|all$|auto$)[a-z0-9-]+$/,
  /^mask-(?:squircle|heart|hexagon(?:-2)?|decagon|pentagon|diamond|square|circle|star(?:-2)?|triangle(?:-[234])?|half-[12])$/,
  /^tab-(?:active|disabled|content|bordered|lifted|xs|sm|md|lg|xl)$/,
  /^status-(?:xs|sm|md|lg|xl|primary|secondary|accent|neutral|info|success|warning|error)$/,
  /^stack-(?:top|bottom|start|end)$/,
];

function isDaisyUiClass(base: string): boolean {
  return (
    daisyExact.has(base) ||
    daisyFamily.test(base) ||
    daisyExplicit.some((pattern) => pattern.test(base)) ||
    daisyColourUtility.test(base)
  );
}

function isColourRemainder(remainder: string): boolean {
  return (
    paletteRemainder.test(remainder) ||
    new RegExp(`^${daisyColours}${opacitySuffix}$`).test(remainder)
  );
}

function isPaletteColour(base: string): boolean {
  const match = colourUtilityPrefix.exec(base);
  return Boolean(match && paletteRemainder.test(match[1]));
}

function isArbitraryFontSize(base: string): boolean {
  const match = /^text-\[([^\]]+)\](?:\/.+)?$/.exec(base);
  if (!match) return false;
  const content = match[1];
  return (
    /^-?[\d.]+(?:px|rem|em|%|vw|vh|ch|pt|cqw)$/.test(content) ||
    /^(?:clamp|calc|min|max)\(/.test(content) ||
    /^(?:length|size|absolute-size|relative-size):/.test(content)
  );
}

function isOffTokenFontSize(base: string): boolean {
  return /^text-(?:xs|sm|base|lg|xl|[2-9]xl)(?:\/.+)?$/.test(base);
}

const radiusPattern = /^rounded(?:-(t|b|l|r|tl|tr|bl|br|s|e|ss|se|ee|es))?(?:-([a-z0-9]+))?$/;

function isArbitraryRadius(base: string): boolean {
  return /^rounded(?:-(?:t|b|l|r|tl|tr|bl|br|s|e|ss|se|ee|es))?-\[.+\]$/.test(base);
}

function isOffTokenRadius(base: string): boolean {
  const match = radiusPattern.exec(base);
  if (!match) return false;
  const step = match[2];
  return step === undefined || !["none", "sm", "md", "lg", "full"].includes(step);
}

function isOffTokenShadow(base: string): boolean {
  const match = /^(drop-)?shadow(?:-(.+))?$/.exec(base);
  if (!match) return false;
  const remainder = match[2];
  if (match[1]) return true;
  if (remainder === undefined) return true;
  if (["overlay", "modal", "none"].includes(remainder)) return false;
  // `shadow-red-500`, `shadow-primary/20`, `shadow-[#fff]` are colours and
  // belong to the colour rules, not the shadow-step rule.
  return !isColourRemainder(remainder);
}

export function classifyClassToken(raw: string): UiRuleId[] {
  const base = normalizeClassToken(raw);
  if (!base) return [];
  if (base.startsWith("text-base-content/")) return ["text-base-content-opacity"];

  const rules: UiRuleId[] = [];
  if (isDaisyUiClass(base)) rules.push("daisyui-class");
  if (isArbitraryFontSize(base)) rules.push("arbitrary-font-size");
  if (isOffTokenFontSize(base)) rules.push("off-token-font-size");
  if (isArbitraryRadius(base)) rules.push("arbitrary-radius");
  else if (isOffTokenRadius(base)) rules.push("off-token-radius");
  if (isOffTokenShadow(base)) rules.push("off-token-shadow");
  if (isPaletteColour(base)) rules.push("palette-colour");
  return rules;
}

// ---------------------------------------------------------------------------
// Transition lists

// Tailwind 4 draws `scale-*`, `translate-*`, and `rotate-*` with the
// individual `scale`, `translate`, and `rotate` properties. An explicit
// transition list that omits the property the same class list animates makes
// that property jump while the rest ease: the popup that "lags" on close.
const animatedIndividualProperty: ReadonlyArray<[RegExp, string]> = [
  [/^-?scale-/, "scale"],
  [/^-?translate-/, "translate"],
  [/^-?rotate-/, "rotate"],
];

/** The property a token animates but `transitionList` leaves out, or null. */
export function transitionMismatches(tokens: readonly string[]): string[] {
  let list: string[] | null = null;
  for (const raw of tokens) {
    const base = normalizeClassToken(raw);
    const explicit = /^transition-\[([^\]]+)\]$/.exec(base);
    if (explicit) list = explicit[1].split(",").map((entry) => entry.trim());
    else if (base === "transition-opacity" || base === "transition-colors") {
      list =
        base === "transition-opacity" ? ["opacity"] : ["color", "background-color", "border-color"];
    } else if (
      base === "transition" ||
      base === "transition-all" ||
      base === "transition-transform"
    ) {
      return [];
    }
  }
  if (!list || list.includes("all")) return [];
  const missing = new Set<string>();
  for (const raw of tokens) {
    const base = normalizeClassToken(raw);
    // A token under a variant (`active:scale-95`, `data-starting-style:scale-95`)
    // is what moves; a bare value with no variant is a resting state.
    if (base === raw.replace(/^!/, "")) continue;
    for (const [pattern, property] of animatedIndividualProperty) {
      if (pattern.test(base) && !list.includes(property)) missing.add(property);
    }
  }
  return [...missing];
}

// ---------------------------------------------------------------------------
// Fact separators

const separatorEntities = /&(?:middot|bull|#183|#8226|#xb7|#x2022);/i;

export function hasFactSeparator(text: string): boolean {
  // A run of bullets is a password mask, not a joiner.
  return (
    /·|(?<!•)•(?!•)/.test(text) || /(?:^|\s)\|(?:\s|$)/.test(text) || separatorEntities.test(text)
  );
}

const humanAttributes = new Set(["title", "aria-label", "placeholder", "alt", "label"]);

const fixedColourFunction = /\b(?:rgba?|hsla?|oklch|oklab|lab|lch|hwb)\(/i;
const styleColourProperties = new Set([
  "color",
  "background",
  "backgroundColor",
  "borderColor",
  "fill",
  "stroke",
]);

function isFixedColourValue(value: string): boolean {
  if (value.includes("var(")) return false;
  return (
    /#[0-9a-f]{3,8}\b/i.test(value) ||
    fixedColourFunction.test(value) ||
    /\b(?:white|black)\b/i.test(value)
  );
}

// ---------------------------------------------------------------------------
// AST walking

type PartCallback = (text: string, pos: number, partialStart: boolean, partialEnd: boolean) => void;

// Visits every statically known string piece of an expression. `partial*` tells
// whether the piece touches a `${}` substitution, so a half class name such as
// `btn-${size}` is not treated as a whole token.
function walkStringParts(node: ts.Node, callback: PartCallback, withObjects: boolean): void {
  const next = (child: ts.Node) => walkStringParts(child, callback, withObjects);
  if (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) {
    callback(node.text, node.getStart() + 1, false, false);
  } else if (ts.isTemplateExpression(node)) {
    callback(node.head.text, node.head.getStart() + 1, false, true);
    for (const span of node.templateSpans) {
      callback(
        span.literal.text,
        span.literal.getStart() + 1,
        true,
        ts.isTemplateMiddle(span.literal),
      );
    }
  } else if (ts.isConditionalExpression(node)) {
    next(node.whenTrue);
    next(node.whenFalse);
  } else if (ts.isBinaryExpression(node)) {
    const kind = node.operatorToken.kind;
    if (kind === ts.SyntaxKind.AmpersandAmpersandToken) {
      next(node.right);
    } else if (kind === ts.SyntaxKind.BarBarToken || kind === ts.SyntaxKind.QuestionQuestionToken) {
      next(node.left);
      next(node.right);
    }
  } else if (
    ts.isParenthesizedExpression(node) ||
    ts.isAsExpression(node) ||
    ts.isSatisfiesExpression(node) ||
    ts.isNonNullExpression(node)
  ) {
    next(node.expression);
  } else if (ts.isArrayLiteralExpression(node)) {
    for (const element of node.elements) {
      next(ts.isSpreadElement(element) ? element.expression : element);
    }
  } else if (withObjects && ts.isObjectLiteralExpression(node)) {
    for (const property of node.properties) {
      if (!ts.isPropertyAssignment(property)) continue;
      if (ts.isStringLiteral(property.name)) {
        callback(property.name.text, property.name.getStart() + 1, false, false);
      }
      next(property.initializer);
    }
  }
}

const classHelpers = new Set(["cx", "clsx", "classNames", "twMerge", "cn"]);

function calleeName(expression: ts.Expression): string | null {
  if (ts.isIdentifier(expression)) return expression.text;
  if (ts.isPropertyAccessExpression(expression)) return expression.name.text;
  return null;
}

function isClassAttribute(name: string): boolean {
  return name === "className" || name.endsWith("ClassName");
}

function attributeName(attribute: ts.JsxAttribute): string {
  return ts.isIdentifier(attribute.name) ? attribute.name.text : attribute.name.getText();
}

function attributeValue(attribute: ts.JsxAttribute): ts.Node | undefined {
  const initializer = attribute.initializer;
  if (!initializer) return undefined;
  return ts.isJsxExpression(initializer) ? initializer.expression : initializer;
}

export type AnalysisScope = { classGates: boolean; factGate: boolean };

export function scopeFor(relative: string): AnalysisScope {
  const isTest = isTestPath(relative);
  return { classGates: !insideUi(relative) && !isTest, factGate: !isTest };
}

export function analyzeFile(relative: string, sourceText: string): UiFinding[] {
  const sourceFile = parseSource(relative, sourceText);
  const findings: UiFinding[] = [];
  const seen = new Set<string>();

  const add = (rule: UiRuleId, pos: number, token: string, message?: string) => {
    const dedupe = `${rule}:${pos}:${token}`;
    if (seen.has(dedupe)) return;
    seen.add(dedupe);
    const { line, character } = sourceFile.getLineAndCharacterOfPosition(pos);
    findings.push({ rule, file: relative, line: line + 1, col: character + 1, token, message });
  };

  for (const imported of readImportsFrom(sourceFile)) {
    for (const violation of importBoundaryViolations(relative, imported.specifier)) {
      const index = sourceText.indexOf(imported.specifier);
      add(violation.rule, Math.max(index, 0), imported.specifier, violation.message);
    }
  }

  const scope = scopeFor(relative);
  if (!scope.classGates && !scope.factGate) return findings;

  const classCallback: PartCallback = (text, pos, partialStart, partialEnd) => {
    for (const match of text.matchAll(/\S+/g)) {
      const atStart = match.index === 0;
      const atEnd = match.index + match[0].length === text.length;
      if ((atStart && partialStart) || (atEnd && partialEnd)) continue;
      for (const rule of classifyClassToken(match[0])) add(rule, pos + match.index, match[0]);
    }
  };
  const separatorCallback: PartCallback = (text, pos) => {
    if (hasFactSeparator(text)) add("fact-separator", pos, text.trim());
  };

  // One class list may be split across `+` and template parts, and it is often
  // held in a constant rather than written in `className`, so the transition
  // check reads every outermost string expression in the file, `src/ui`
  // included.
  if (!isTestPath(relative)) {
    const checkRoot = (root: ts.Node) => {
      const tokens: string[] = [];
      const collect = (node: ts.Node) => {
        if (
          ts.isStringLiteral(node) ||
          ts.isNoSubstitutionTemplateLiteral(node) ||
          ts.isTemplateHead(node) ||
          ts.isTemplateMiddle(node) ||
          ts.isTemplateTail(node)
        ) {
          tokens.push(...(node.text.match(/\S+/g) ?? []));
        }
        ts.forEachChild(node, collect);
      };
      collect(root);
      if (!tokens.some((token) => normalizeClassToken(token).startsWith("transition"))) return;
      for (const property of transitionMismatches(tokens)) {
        add(
          "transition-property-mismatch",
          root.getStart(),
          property,
          `this class list animates \`${property}\` but its transition list leaves it out; Tailwind 4 animates \`${property}\` as its own property (use the recipes in ui/motion.ts)`,
        );
      }
    };
    const isStringish = (node: ts.Node) =>
      ts.isStringLiteral(node) ||
      ts.isNoSubstitutionTemplateLiteral(node) ||
      ts.isTemplateExpression(node) ||
      (ts.isBinaryExpression(node) && node.operatorToken.kind === ts.SyntaxKind.PlusToken);
    const findRoots = (node: ts.Node, insideString: boolean) => {
      const stringish = isStringish(node);
      if (stringish && !insideString) checkRoot(node);
      ts.forEachChild(node, (child) => findRoots(child, insideString || stringish));
    };
    findRoots(sourceFile, false);
  }

  function visit(node: ts.Node): void {
    if (ts.isJsxAttribute(node)) {
      const name = attributeName(node);
      const value = attributeValue(node);
      if (value) {
        if (scope.classGates && isClassAttribute(name)) {
          walkStringParts(value, classCallback, true);
        }
        if (scope.classGates && name === "style" && ts.isObjectLiteralExpression(value)) {
          for (const property of value.properties) {
            if (
              ts.isPropertyAssignment(property) &&
              (ts.isIdentifier(property.name) || ts.isStringLiteral(property.name)) &&
              styleColourProperties.has(property.name.text) &&
              (ts.isStringLiteral(property.initializer) ||
                ts.isNoSubstitutionTemplateLiteral(property.initializer)) &&
              isFixedColourValue(property.initializer.text)
            ) {
              add(
                "palette-colour",
                property.initializer.getStart(),
                `${property.name.text}: ${property.initializer.text}`,
              );
            }
          }
        }
        if (scope.factGate && humanAttributes.has(name)) {
          walkStringParts(value, separatorCallback, false);
        }
      }
    } else if (ts.isCallExpression(node)) {
      const name = calleeName(node.expression);
      if (scope.classGates && name && classHelpers.has(name)) {
        for (const argument of node.arguments) {
          walkStringParts(
            ts.isSpreadElement(argument) ? argument.expression : argument,
            classCallback,
            true,
          );
        }
      }
      if (scope.factGate && name === "t" && node.arguments.length >= 2) {
        walkStringParts(node.arguments[1], separatorCallback, false);
      }
    } else if (ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) {
      if (scope.classGates && ts.isIdentifier(node.tagName) && node.tagName.text === "dialog") {
        add("native-dialog", node.getStart(), "<dialog>");
      }
    } else if (ts.isJsxText(node)) {
      if (scope.factGate) {
        const raw = sourceText.slice(node.pos, node.end);
        if (raw.trim() !== "" && hasFactSeparator(raw)) {
          const match =
            /·|(?<!•)•(?!•)|(?:^|\s)\|(?:\s|$)|&(?:middot|bull|#183|#8226|#xb7|#x2022);/i.exec(raw);
          add("fact-separator", node.pos + (match?.index ?? 0), raw.trim());
        }
      }
    } else if (
      ts.isJsxExpression(node) &&
      node.expression &&
      (ts.isJsxElement(node.parent) || ts.isJsxFragment(node.parent))
    ) {
      if (scope.factGate) walkStringParts(node.expression, separatorCallback, false);
    }
    ts.forEachChild(node, visit);
  }

  visit(sourceFile);
  return findings;
}

// ---------------------------------------------------------------------------
// Copy budgets

// The length a slot may hold, in characters, per language: a sentence that
// explains a row, field or section, and anything else. Long explanation goes
// behind a Disclosure (`…disclosure` keys), not into the page.
const copyBudgets: Record<string, { description: number; other: number }> = {
  en: { description: 100, other: 160 },
  zh: { description: 50, other: 80 },
};
const descriptionKey =
  /(?:description|desc|hint|sentence|subtitle|help|caption|note|explain|intro|summary|purpose|lead)(?:_[a-z]+)?$/i;
const exemptCopyKey = /disclosure$/i;

/** The budget a locale value breaks, or null. */
export function copyBudgetExcess(
  language: string,
  key: string,
  value: string,
): { limit: number; length: number } | null {
  const budget = copyBudgets[language];
  const leaf = key.split(".").pop() ?? key;
  if (!budget || exemptCopyKey.test(leaf)) return null;
  const limit = descriptionKey.test(leaf) ? budget.description : budget.other;
  // UTF-16 units: every catalog character is in the Basic Multilingual Plane.
  const length = value.length;
  return length > limit ? { limit, length } : null;
}

export function analyzeLocale(relative: string, jsonText: string): UiFinding[] {
  const findings: UiFinding[] = [];
  const catalog = JSON.parse(jsonText) as unknown;
  const language = /(?:^|\/)locales\/([a-z]{2})(?:-[A-Z]{2})?\//.exec(relative)?.[1] ?? "";

  function walk(value: unknown, keyPath: string[]): void {
    if (typeof value === "string") {
      const excess = copyBudgetExcess(language, keyPath.join("."), value);
      if (excess) {
        findings.push({
          rule: "copy-budget",
          file: relative,
          line: 0,
          col: 0,
          token: value,
          key: keyPath.join("."),
          message: `${excess.length} characters; this slot holds ${excess.limit}. Say it shorter, or move the explanation behind a Disclosure`,
        });
      }
      if (hasFactSeparator(value)) {
        findings.push({
          rule: "fact-separator",
          file: relative,
          line: 0,
          col: 0,
          token: value,
          key: keyPath.join("."),
        });
      }
    } else if (typeof value === "object" && value !== null) {
      for (const [key, child] of Object.entries(value)) walk(child, [...keyPath, key]);
    }
  }

  walk(catalog, []);
  return findings;
}

// ---------------------------------------------------------------------------
// Baseline

export type CountMap = Record<string, Record<string, number>>;

export function countFindings(findings: readonly UiFinding[]): CountMap {
  const counts: CountMap = {};
  for (const finding of findings) {
    if (hardRuleIds.has(finding.rule)) continue;
    const rule = (counts[finding.rule] ??= {});
    rule[finding.file] = (rule[finding.file] ?? 0) + 1;
  }
  return counts;
}

export function sortBaseline(baseline: CountMap): CountMap {
  const sorted: CountMap = {};
  for (const rule of Object.keys(baseline).sort()) {
    const files = baseline[rule];
    const sortedFiles: Record<string, number> = {};
    for (const file of Object.keys(files).sort()) {
      if (files[file] > 0) sortedFiles[file] = files[file];
    }
    if (Object.keys(sortedFiles).length > 0) sorted[rule] = sortedFiles;
  }
  return sorted;
}

export function serializeBaseline(baseline: CountMap): string {
  return `${JSON.stringify(sortBaseline(baseline), null, 2)}\n`;
}

export function baselineGrowth(counts: CountMap, baseline: CountMap): string[] {
  const growth: string[] = [];
  for (const [rule, files] of Object.entries(counts)) {
    for (const [file, count] of Object.entries(files)) {
      const allowed = baseline[rule]?.[file];
      if (allowed === undefined) {
        growth.push(`${rule}: ${file} is not in the baseline (${count})`);
      } else if (count > allowed) {
        growth.push(`${rule}: ${file} grows from ${allowed} to ${count}`);
      }
    }
  }
  return growth.sort();
}

export function formatFinding(finding: UiFinding): string {
  const where = finding.key
    ? `${finding.file}:${finding.key}`
    : `${finding.file}:${finding.line}:${finding.col}`;
  const suffix = finding.message ? ` ${finding.message}` : "";
  return `${where}: [${finding.rule}] '${finding.token}'${suffix}`;
}

// Messages for a finding set measured against the baseline. Hard rules always
// report; baselined rules report a file when it exceeds its count (every
// location is listed) or when the baseline is larger than reality.
export function compareToBaseline(findings: readonly UiFinding[], baseline: CountMap): string[] {
  const messages: string[] = [];
  const counts = countFindings(findings);

  for (const finding of findings) {
    if (hardRuleIds.has(finding.rule)) messages.push(formatFinding(finding));
  }

  for (const [rule, files] of Object.entries(counts)) {
    for (const [file, count] of Object.entries(files)) {
      const allowed = baseline[rule]?.[file] ?? 0;
      if (count > allowed) {
        messages.push(
          `${file}: [${rule}] ${count} found, baseline allows ${allowed}; fix the new uses, never raise the baseline`,
        );
        for (const finding of findings) {
          if (finding.rule === rule && finding.file === file) {
            messages.push(`  ${formatFinding(finding)}`);
          }
        }
      }
    }
  }

  for (const [rule, files] of Object.entries(baseline)) {
    for (const [file, allowed] of Object.entries(files)) {
      const count = counts[rule]?.[file] ?? 0;
      if (count < allowed) {
        messages.push(
          `${file}: [${rule}] baseline lists ${allowed} but only ${count} found; lower it with 'node scripts/check-source-boundaries.ts --update-ui-baseline'`,
        );
      }
    }
  }

  return messages;
}

export function baselineTotals(baseline: CountMap): Record<string, number> {
  const totals: Record<string, number> = {};
  for (const rule of Object.keys(baseline).sort()) {
    totals[rule] = Object.values(baseline[rule]).reduce((sum, count) => sum + count, 0);
  }
  return totals;
}
