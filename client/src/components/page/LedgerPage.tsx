// Ledger grammar: a page made of facts (mirrors web/src/components/page/LedgerPage.tsx).
// A scrollable column of two-column `Section`s capped at 1024 px (`max-w-5xl`).
import { context, Scroll, signal, View, type Accessor } from "nsh";
import type { JSX } from "nsh/jsx-runtime";

/** Current inner width of the enclosing LedgerPage, so Section and Group adapt cleanly. */
export const LedgerWidthContext = context<Accessor<number>>(() => 1024);

interface LedgerPageBase {
  /** A `PageHeader`. */
  header: JSX.Element;
  /** `Section`s. */
  children?: JSX.Element;
}

interface StatusLedgerPageProps extends LedgerPageBase {
  /** A status page answers "does anything need me?" in its first sentence. */
  kind: "status";
  /** A `StatusSentence`. Required: the healthy state is said in words. */
  status: JSX.Element;
  /** An `AttentionGroup`; present only while something needs the person. */
  attention?: JSX.Element;
}

interface PlainLedgerPageProps extends LedgerPageBase {
  kind?: "plain";
  status?: never;
  attention?: never;
}

export type LedgerPageProps = StatusLedgerPageProps | PlainLedgerPageProps;

export function LedgerPage(props: LedgerPageProps) {
  const width = signal(1024);
  const compact = () => width() < 640;

  return (
    <LedgerWidthContext.Provider value={width}>
      <Scroll
        class="min-h-0 flex-1 bg-bg"
        onLayout={(e) => {
          if (e.bounds.size.width > 0) width.set(e.bounds.size.width);
        }}
      >
        <View class={`w-full max-w-5xl gap-8 pb-12 pt-5 ${compact() ? "px-4" : "px-6"}`}>
          <View class="gap-3">
            {props.header}
            <If when={props.kind === "status" && Boolean(props.status)}>{props.status}</If>
          </View>
          <If when={props.kind === "status" && Boolean(props.attention)}>{props.attention}</If>
          {props.children}
        </View>
      </Scroll>
    </LedgerWidthContext.Provider>
  );
}
