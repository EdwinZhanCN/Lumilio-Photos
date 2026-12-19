// Plurals for the two shipped languages (D7). nsh/i18n has no plural rules
// and QuickJS has no Intl.PluralRules (contract 5): en picks `.one` for 1 and
// `.other` otherwise; zh has one form, which the conversion copies to both.
import { t } from "nsh/i18n";

const numbers = new Intl.NumberFormat();
// Plural keys are built at run time, so they cannot be checked as literals.
const translate = t as unknown as (key: string, params: Record<string, string | number>) => string;

/** The plural form of `key` for `count`, with `%{count}` formatted. */
export function tn(key: string, count: number, params: Record<string, string | number> = {}): string {
  const form = count === 1 ? "one" : "other";
  return translate(`${key}.${form}`, { ...params, count: numbers.format(count) });
}

/**
 * A key the Server sends, such as a cloud provider's title or field label
 * (web/'s createProviderTextResolver). The shipped providers' keys are in the
 * catalog; a key this build does not know shows as itself.
 */
export function tServer(key: string | undefined, params: Record<string, string | number> = {}): string {
  return key ? translate(key, params) : "";
}
