// @ts-nocheck
/* eslint-disable */
// Fixture for scripts/ui-gates.test.ts. Never compiled into the app.

type Mode = "a" | "b";
const pattern = /a|b/;
const either = pattern.test("a|b") || false;

export const Pass = ({ a, b }: { a: string; b: string }) => (
  <div title="Taken at noon">
    <span>{a}</span>
    <span>{b}</span>
    <input placeholder="••••••••" aria-label="Password" />
    <span className="a|b">{either ? a || b : null}</span>
    <p>{t("key.plain", "Photos in {{count}} albums")}</p>
  </div>
);
export type { Mode };
