import { useState } from "react";
import { useI18n } from "@/lib/i18n.tsx";
import { fmt } from "../format";
import { getWidget } from "../registry";
import { PinButton } from "../PinButton";
import type { WidgetSource } from "../types";
import { useWidgetData } from "../useWidgetData";
import { EmptyState, ErrorState, LoadingState } from "../views/states";
import { MoreMenu } from "./MoreMenu";

interface InlineWidgetCardProps {
  refId: string;
  threadId: string;
  /** The assistant's chosen initial view; the person can switch it locally before pinning. */
  widget: string;
  count: number;
  title?: string;
}

/** A result rendered inline in the conversation: a hairline card with its title
 * and count, a fixed-height body, and the Pin action. */
export function InlineWidgetCard({ refId, threadId, widget, count, title }: InlineWidgetCardProps) {
  const { t, i18n } = useI18n();
  const locale = i18n.language;
  const [view, setView] = useState(widget);
  const definition = getWidget(view);
  const source: WidgetSource = { kind: "ref", refId, threadId };
  const data = useWidgetData(source, { count, title, mode: "live" });

  if (!definition) {
    return (
      <p className="my-2 text-caption text-fg-muted">
        {t("lumilio.widgets.unknown", "This result type is not supported: {{type}}", {
          type: view,
        })}
      </p>
    );
  }

  const View = definition.View;
  let body;
  if (data.state === "loading") body = <LoadingState />;
  else if (data.state === "error") body = <ErrorState />;
  else if (data.state === "empty") body = <EmptyState />;
  else body = <View data={data} source={source} />;

  return (
    <article className="my-3 flex w-full flex-col overflow-hidden rounded-lg border border-border bg-bg">
      <header className="flex h-10 shrink-0 items-center gap-2 border-b border-border pr-1 pl-3">
        <h3 className="min-w-0 truncate text-body font-medium">
          {data.title || t("lumilio.widgets.untitled", "Untitled")}
        </h3>
        <span className="shrink-0 text-caption text-fg-subtle tabular-nums">
          {fmt(data.count, locale)}
        </span>
        <div className="ml-auto flex shrink-0 items-center">
          <MoreMenu view={view} onViewChange={setView} />
        </div>
      </header>
      <div className="h-48 p-3">{body}</div>
      <footer className="flex items-center justify-end border-t border-border px-1 py-1">
        <PinButton refId={refId} threadId={threadId} widget={view} title={data.title} />
      </footer>
    </article>
  );
}
