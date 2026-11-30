import type { ReactNode } from "react";
import { cx } from "@lumilio/ui";

interface LedgerPageBase {
  /** A `PageHeader`. */
  header: ReactNode;
  /** `Section`s. */
  children: ReactNode;
  className?: string;
}

interface StatusLedgerPageProps extends LedgerPageBase {
  /** A status page answers "does anything need me?" in its first sentence. */
  kind: "status";
  /** A `StatusSentence`. Required: the healthy state is said in words. */
  status: ReactNode;
  /** An `AttentionGroup`; present only while something needs the person. */
  attention?: ReactNode;
}

interface PlainLedgerPageProps extends LedgerPageBase {
  kind?: "plain";
  status?: never;
  attention?: never;
}

export type LedgerPageProps = StatusLedgerPageProps | PlainLedgerPageProps;

/** Ledger grammar: a page made of facts. A column of sections of grouped rows. */
export function LedgerPage(props: LedgerPageProps) {
  const { header, children, className } = props;
  return (
    <div data-grammar="ledger" className={cx("h-full min-h-0 overflow-y-auto bg-bg", className)}>
      <div className="flex w-full max-w-5xl flex-col gap-8 px-4 pt-5 pb-12 sm:px-6">
        <div className="flex flex-col gap-3">
          {header}
          {props.kind === "status" ? props.status : null}
        </div>
        {props.kind === "status" && props.attention ? props.attention : null}
        {children}
      </div>
    </div>
  );
}
