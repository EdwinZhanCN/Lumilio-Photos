// @ts-nocheck
/* eslint-disable */
// Fixture for scripts/ui-gates.test.ts. Never compiled into the app.

export const Fail = ({ on }) => (
  <div className="text-xs md:text-sm text-base">
    <span className={on ? "text-lg" : "text-2xl"} />
    <i className={cx("text-9xl", "text-sm/6", "hover:text-xl")} />
  </div>
);
