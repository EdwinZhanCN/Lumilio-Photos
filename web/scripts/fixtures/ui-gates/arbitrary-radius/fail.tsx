// @ts-nocheck
/* eslint-disable */
// Fixture for scripts/ui-gates.test.ts. Never compiled into the app.

export const Fail = ({ on }) => (
  <div className="rounded-[20px] md:rounded-t-[0.5rem]">
    <span className={on ? "rounded-bl-[3px]" : "rounded-[var(--r)]"} />
  </div>
);
