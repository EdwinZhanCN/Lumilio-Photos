// @ts-nocheck
/* eslint-disable */
// Fixture for scripts/ui-gates.test.ts. Never compiled into the app.

export const Fail = ({ on }) => (
  <div className="shadow shadow-sm hover:shadow-lg shadow-2xl">
    <span className={on ? "drop-shadow-md" : "shadow-[0_1px_2px_black]"} />
    <i className={cx("drop-shadow", "shadow-xl", "shadow-inner")} />
  </div>
);
