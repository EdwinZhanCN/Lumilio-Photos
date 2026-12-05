// @ts-nocheck
/* eslint-disable */
// Fixture for scripts/ui-gates.test.ts. Never compiled into the app.

export const Fail = ({ on }) => (
  <div className="rounded md:rounded-xl rounded-2xl rounded-3xl">
    <span className={on ? "rounded-box" : "rounded-field"} />
    <i className={cx("rounded-selector", "rounded-xs", "rounded-t-xl", "rounded-t")} />
  </div>
);
