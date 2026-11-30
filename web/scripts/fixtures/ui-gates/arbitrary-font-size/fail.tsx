// @ts-nocheck
/* eslint-disable */
// Fixture for scripts/ui-gates.test.ts. Never compiled into the app.

export const Fail = ({ on }) => (
  <div className="text-[13px] md:text-[0.8rem]">
    <span className={on ? "text-[clamp(1rem,2vw,2rem)]" : "text-[length:var(--size)]"} />
    <i className={cx("text-[calc(1rem+2px)]/5")} />
  </div>
);
