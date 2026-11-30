// @ts-nocheck
/* eslint-disable */
// Fixture for scripts/ui-gates.test.ts. Never compiled into the app.

export const Fail = ({ on }) => (
  <div className="bg-blue-500 text-white border-black/10 hover:bg-slate-100">
    <span className={on ? "text-[#fff]" : "bg-[rgb(0_0_0/0.5)] fill-[oklch(0.7_0.1_200)]"} />
    <i className={cx("ring-red-500", "from-indigo-500 to-purple-600", "divide-neutral-200")} />
    <b style={{ color: "#ff0000", backgroundColor: "rgb(1, 2, 3)", fill: "white" }} />
    <s className="shadow-red-500/20 stroke-[hsl(10_10%_10%)]" />
  </div>
);
