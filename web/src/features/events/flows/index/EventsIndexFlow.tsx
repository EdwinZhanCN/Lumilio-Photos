import { useState } from "react";
import { EyeOff } from "lucide-react";
import { Button, SegmentedControl, Skeleton } from "@lumilio/ui";
import { PageHeader, TablePage } from "@/components/page";
import {
  CollectionState,
  CoverTile,
  EmptyState,
  LoadMore,
  TileGrid,
} from "@/components/collection";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { BrowseScopeSelect } from "@/features/repositories";
import { useMessage } from "@/features/notifications";
import { localizeProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n";
import { useEventRebuild, useEventRebuildStatus, useEvents } from "../../api/useEvents";
import { eventDateRange, eventName, eventTitle } from "../../model/event";
import { eventFrames } from "../../model/frames";
import { ContactSheet } from "./ContactSheet";

function EventSheetsSkeleton() {
  return (
    <TileGrid minTile={240}>
      {Array.from({ length: 6 }, (_, index) => (
        <div key={index} className="flex flex-col gap-2">
          <Skeleton className="aspect-4/3 w-full" />
          <Skeleton className="h-4 w-32" />
        </div>
      ))}
    </TileGrid>
  );
}

/** Events index: a Table page of contact sheets, each titled by its dates. */
export function EventsIndexFlow() {
  const { t, i18n } = useI18n();
  const showMessage = useMessage();
  const locale = i18n.resolvedLanguage || i18n.language;
  const [includeHidden, setIncludeHidden] = useState(false);
  const query = useEvents({ includeHidden });
  const rebuildStatus = useEventRebuildStatus();
  const { rebuild, isRebuilding } = useEventRebuild();
  useBreadcrumbs([{ label: t("events.title", "Events") }]);

  const events = query.data?.pages.flatMap((page) => page.events ?? []) ?? [];
  const status = query.isPending
    ? "loading"
    : query.isError && events.length === 0
      ? "error"
      : events.length === 0
        ? "empty"
        : "ready";
  const rebuilding = Boolean(rebuildStatus.data?.pending) || isRebuilding;
  const undated = t("events.undated", "Undated");

  const startRebuild = async () => {
    try {
      await rebuild();
    } catch (error) {
      showMessage(
        "error",
        localizeProblem(error, t, t("events.rebuildError", "Events could not be rebuilt.")),
      );
    }
  };

  return (
    <TablePage
      header={
        <PageHeader
          title={t("events.title", "Events")}
          // The list is cursor-paged and carries no total: a count is true only once every page is in.
          count={status === "ready" && !query.hasNextPage ? events.length : undefined}
          actions={
            <>
              <BrowseScopeSelect />
              <SegmentedControl
                size="sm"
                aria-label={t("events.hiddenFilter", "Events shown")}
                value={includeHidden ? "all" : "visible"}
                onValueChange={(next) => setIncludeHidden(next === "all")}
                options={[
                  { value: "visible", label: t("events.visibleTab", "Visible") },
                  { value: "all", label: t("events.allTab", "All") },
                ]}
              />
            </>
          }
        />
      }
    >
      <CollectionState
        status={status}
        loading={<EventSheetsSkeleton />}
        empty={
          <EmptyState
            icon="events"
            title={t("events.emptyTitle", "No Events yet")}
            sentence={
              rebuilding
                ? t(
                    "events.rebuildingSentence",
                    "Events are being assembled and will appear here when that finishes.",
                  )
                : t("events.emptyDescription", "Rebuild to organize your assets by time and place.")
            }
            action={
              rebuilding ? undefined : (
                <Button pending={isRebuilding} onClick={() => void startRebuild()}>
                  {t("events.rebuild", "Rebuild Events")}
                </Button>
              )
            }
          />
        }
        error={{
          message: localizeProblem(
            query.error,
            t,
            t("events.loadError", "Events could not be loaded."),
          ),
          onRetry: () => void query.refetch(),
        }}
      >
        <TileGrid minTile={240} aria-label={t("events.title", "Events")}>
          {events.map((event) => {
            const named = eventName(event) !== undefined;
            const range = eventDateRange(event, locale);
            // A named Event moves its dates to the caption line. The place line
            // is absent until the Server names places.
            const caption =
              (named && range) || event.is_hidden ? (
                <span className="inline-flex items-center gap-2">
                  {named ? <span>{range}</span> : null}
                  {event.is_hidden ? (
                    <span className="inline-flex items-center gap-1">
                      <EyeOff className="size-3" aria-hidden="true" />
                      {t("events.hiddenBadge", "Hidden")}
                    </span>
                  ) : null}
                </span>
              ) : undefined;
            return (
              <CoverTile
                key={event.event_id}
                to={`/collections/events/${event.event_id}`}
                aspect="4/3"
                cover={<ContactSheet frames={eventFrames(event)} />}
                title={eventTitle(event, locale, undated)}
                caption={caption}
                countLabel={t("events.assetCount", "{{count}} assets", {
                  count: event.displayable_count ?? event.media_count ?? 0,
                })}
              />
            );
          })}
        </TileGrid>
        {query.hasNextPage ? (
          <LoadMore
            status={
              query.isFetchNextPageError ? "error" : query.isFetchingNextPage ? "pending" : "idle"
            }
            onLoadMore={() => void query.fetchNextPage()}
          />
        ) : null}
      </CollectionState>
    </TablePage>
  );
}
