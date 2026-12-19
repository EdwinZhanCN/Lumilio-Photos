import type { Locator } from "playwright/test";

/**
 * One fact of a client definition list (a label beside its value): the row
 * that holds the label. The list has no list semantics, so the row is found
 * from the label's text node: its Text, then the row around it.
 */
export function fact(scope: Locator, label: string | RegExp): Locator {
  const text =
    typeof label === "string" ? scope.getByText(label, { exact: true }) : scope.getByText(label);
  return text.filter({ visible: true }).first().locator("xpath=../..");
}
