import { useState, type KeyboardEvent } from "react";
import { Link } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { Input } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { fmt } from "../format";
import { getWidget } from "../registry";
import { widgetDelta, type AgentPinDTO, type WidgetSource } from "../types";
import { useWidgetData } from "../useWidgetData";
import { EmptyState, ErrorState, LoadingState } from "../views/states";
import { MoreMenu } from "./MoreMenu";

interface PinCardProps {
  pin: AgentPinDTO;
  onRename: (title: string) => void;
  onViewChange: (view: string) => void;
  onRemove: () => void;
  /** Called when the pin is opened in the library, so a full-screen panel can step aside. */
  onOpen?: () => void;
}

/** A pinned result: pin, then widget data, then the selected view, in a
 * hairline card. The body opens the pin's assets in the library. */
export function PinCard({ pin, onRename, onViewChange, onRemove, onOpen }: PinCardProps) {
  const { t, i18n } = useI18n();
  const locale = i18n.language;
  const queryClient = useQueryClient();
  const view = pin.widget ?? "";
  const definition = getWidget(view);
  const pinId = pin.pin_id ?? "";
  const source: WidgetSource = { kind: "pin", pinId };
  const data = useWidgetData(source, {
    count: pin.count ?? 0,
    title: pin.title ?? undefined,
    mode: pin.mode ?? "frozen",
  });
  const [renaming, setRenaming] = useState(false);
  const [draft, setDraft] = useState("");

  const commit = () => {
    setRenaming(false);
    const next = draft.trim();
    if (next && next !== (pin.title ?? "")) onRename(next);
  };
  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "Enter") commit();
    else if (event.key === "Escape") {
      event.stopPropagation();
      setRenaming(false);
    }
  };

  if (!definition) {
    return (
      <p className="text-caption text-fg-muted">
        {t("lumilio.widgets.unknown", "This result type is not supported: {{type}}", {
          type: view,
        })}
      </p>
    );
  }

  const View = definition.View;
  // Refetch the pin's facet and asset metadata (loose key match across its options).
  const retry = () =>
    void queryClient.invalidateQueries({ queryKey: ["get", "/api/v1/agent/pins/{id}"] });

  let body;
  if (data.state === "loading") body = <LoadingState />;
  else if (data.state === "error") body = <ErrorState onRetry={retry} />;
  else if (data.state === "empty") body = <EmptyState />;
  else body = <View data={data} source={source} />;

  const delta = widgetDelta(data);
  const title = data.title || t("lumilio.widgets.untitled", "Untitled");

  return (
    <article className="flex w-full flex-col overflow-hidden rounded-lg border border-border bg-bg">
      <header className="flex h-10 shrink-0 items-center gap-2 border-b border-border pr-1 pl-3">
        {renaming ? (
          <Input
            size="sm"
            autoFocus
            value={draft}
            aria-label={t("lumilio.widgets.menu.rename", "Rename")}
            onChange={(event) => setDraft(event.target.value)}
            onBlur={commit}
            onKeyDown={onKeyDown}
            className="min-w-0 flex-1"
          />
        ) : (
          <>
            <h3 className="min-w-0 truncate text-body font-medium">{title}</h3>
            <span className="shrink-0 text-caption text-fg-subtle tabular-nums">
              {fmt(data.count, locale)}
            </span>
          </>
        )}
        <div className="ml-auto flex shrink-0 items-center">
          <MoreMenu
            view={view}
            onViewChange={onViewChange}
            onRename={() => {
              setDraft(pin.title ?? "");
              setRenaming(true);
            }}
            onRemove={onRemove}
          />
        </div>
      </header>
      <div className="h-48 p-3">
        {data.state === "ready" ? (
          <Link
            to={`/assets?pin=${pinId}`}
            state={{
              from: "/collections/pinboard",
              fromLabel: t("shell.nav.pinboard", "Pinboard"),
              label: pin.title ?? undefined,
            }}
            aria-label={title}
            onClick={onOpen}
            className="block h-full"
          >
            {body}
          </Link>
        ) : (
          body
        )}
      </div>
      <footer className="flex h-8 items-center gap-3 border-t border-border px-3 text-caption text-fg-subtle">
        <span>
          {data.mode === "live"
            ? t("lumilio.widgets.live", "Live")
            : t("lumilio.widgets.frozen", "Frozen")}
        </span>
        {delta > 0 && (
          <span className="tabular-nums">
            {t("lumilio.widgets.stat.newDelta", "+{{count}} new", { count: delta })}
          </span>
        )}
      </footer>
    </article>
  );
}
