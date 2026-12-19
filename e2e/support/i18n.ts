import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";
import { parse } from "yaml";
import { repositoryRoot } from "./docker.ts";

type Entry = { en?: string; zh?: string };

/**
 * The client's catalogs: `client/locales/*.yml`, nsh/i18n `_version: 2` files
 * whose keys are flat dotted names, each with an `en` and a `zh` string.
 */
const localesRoot = path.join(repositoryRoot, "client/locales");
const catalog = new Map<string, Entry>();
for (const file of readdirSync(localesRoot).filter((name) => name.endsWith(".yml"))) {
  const document = parse(readFileSync(path.join(localesRoot, file), "utf8")) as Record<
    string,
    unknown
  >;
  for (const [key, value] of Object.entries(document)) {
    if (key === "_version" || !value || typeof value !== "object") continue;
    catalog.set(key, value as Entry);
  }
}

/**
 * The catalog entry for `key`. A counted label has a `.one` and an `.other`
 * form; `label_one` / `label_other` name them the way a counted key reads in
 * a spec, so `t("…label_one", { count: 1 })` is the singular.
 */
function entry(key: string): Entry {
  const direct = catalog.get(key);
  if (direct) return direct;
  const plural = /_(one|other)$/.exec(key);
  const form = plural ? catalog.get(`${key.slice(0, plural.index)}.${plural[1]}`) : undefined;
  if (form) return form;
  throw new Error(`missing i18n key: ${key}`);
}

function resolve(language: "en" | "zh", key: string, vars: Record<string, string | number>): string {
  const value = entry(key)[language];
  if (typeof value !== "string") throw new Error(`missing ${language} string for i18n key: ${key}`);
  return value.replace(/%\{(\w+)\}/g, (whole, name: string) =>
    name in vars ? String(vars[name]) : whole,
  );
}

/**
 * Resolves an accessible name from the `en` strings the client renders under
 * `locale: "en-US"`, so specs never hardcode UI copy. Rewording a string keeps
 * tests passing; renaming a key fails them, which is the structural change that
 * should fail.
 */
export function t(key: string, vars: Record<string, string | number> = {}): string {
  return resolve("en", key, vars);
}

/**
 * The same key resolved from the `zh` strings, for the spec that switches the
 * interface language and must read what the client renders afterwards.
 */
export function tz(key: string, vars: Record<string, string | number> = {}): string {
  return resolve("zh", key, vars);
}
