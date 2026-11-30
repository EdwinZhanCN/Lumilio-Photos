// @ts-nocheck
/* eslint-disable */
// Fixture for scripts/ui-gates.test.ts. Never compiled into the app.

export function Pass({ on, size }) {
  return (
    <div className="flex items-center gap-2 bg-bg-raised text-fg hover:bg-hover">
      <table className="table-auto table-fixed table-cell">
        <tbody className="table-row-group" />
      </table>
      <ul className="list-disc list-none list-inside list-decimal">
        <li className="select-none select-text select-all select-auto" />
      </ul>
      <i className="filter-none mask-none mask-clip-border" />
      <b className={cx("text-accent-text border-border-strong data-[state=open]:bg-hover", { "bg-accent-soft": on })} />
      <u className={`px-2 btn-${size} ${on ? "text-danger" : "text-fg-muted"}`} />
      <p className="[&_svg]:size-4 text-body font-medium bg-media-black text-on-media" />
    </div>
  );
}
