// @ts-nocheck
/* eslint-disable */
// Fixture for scripts/ui-gates.test.ts. Never compiled into the app.

export function Fail({ on, size }) {
  return (
    <div className="btn btn-primary hover:modal md:!badge border-error/40">
      <span className={on ? "card-body" : "bg-base-200"} />
      <i className={cx("text-primary", { "alert-error": on })} />
      <b className={`menu ${on ? "x" : "y"}`} />
      <u className={clsx("flex", on && "dropdown", ["tabs", "select-sm"])} />
      <s className={`px-2 btn-${size}`} />
      <p className="table list filter label status stack mask link footer steps hero loading" />
    </div>
  );
}
