// @ts-nocheck
/* eslint-disable */
// Fixture for scripts/ui-gates.test.ts. Never compiled into the app.

export const Fail = ({ a, b, on }) => (
  <div title={`Taken ${a} · ${b}`}>
    <span>{a} · {b}</span>
    <span>{a} | {b}</span>
    <span>{a} • {b}</span>
    <span>{on ? " · " : ""}</span>
    <span>{"|"}</span>
    <input placeholder="Name | Email" aria-label="Date • place" />
    <img alt="x · y" />
    <p>{t("key.joined", "Photos · {{count}}")}</p>
  </div>
);
