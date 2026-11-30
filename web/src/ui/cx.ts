export type ClassValue = string | false | null | undefined;

/** Joins class names, skipping falsy entries. The only class helper in `@lumilio/ui`. */
export function cx(...values: ClassValue[]): string {
  let out = "";
  for (const value of values) {
    if (!value) continue;
    out = out ? `${out} ${value}` : value;
  }
  return out;
}
