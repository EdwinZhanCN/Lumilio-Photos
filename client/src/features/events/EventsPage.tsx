// web/'s Events index (first slice): Events by date, each opening its page,
// the next page loading as the end nears, with Visible / All and Rebuild
// Events when there are none. An Event's cover is its contact sheet, over its
// dates and the places it was photographed at.
import { signal, untracked } from "nsh";
import { t } from "nsh/i18n";
import { Button } from "lumilio-ui";
import { PageHeader, TablePage } from "../../components/page";
import { CollectionState, CoverTile, EmptyState, TileList } from "../../components/collection";
import { SegmentedControl } from "lumilio-ui/controls";
import { tn } from "../../lib/i18n";
import { onLibraryChange } from "../../lib/libraryVersion";
import { effectiveLanguage } from "../../lib/preferences";
import { createPagedList } from "../../lib/pagedList";
import { localizeAPIProblem } from "../../lib/problem";
import { toast } from "../../lib/toast";
import { EVENTS_PAGE, listEvents, rebuildEvents } from "./api";
import { ContactSheet } from "./ContactSheet";
import { eventPlaces, eventTitle, type EventSummary } from "./model";

export function EventsPage(props: { navigate: (path: string) => void }) {
  const showAll = signal(false);
  const rebuilding = signal(false);
  const events = createPagedList({
    size: EVENTS_PAGE,
    read: (cursor: string | undefined, limit) => listEvents(showAll(), cursor, limit).then((page) => ({ items: page.events, total: page.total, next: page.nextCursor })),
    key: (event: EventSummary) => event.event_id,
    failed: (error) => localizeAPIProblem(error, t("events.loadError")),
  });
  // Untracked: the body runs once, and the read asks for Visible / All.
  untracked(() => void events.start());
  onLibraryChange(() => void events.again());
  async function rebuild() {
    rebuilding.set(true);
    try {
      await rebuildEvents();
    } catch (error) {
      toast(localizeAPIProblem(error, t("events.rebuildError")), { tone: "danger" });
    } finally {
      rebuilding.set(false);
    }
  }
  const undated = () => t("events.undated");
  return (
    <TablePage
      header={
        <PageHeader
          title={t("events.title")}
          count={events.status() === "ready" ? events.total() : undefined}
          actions={
            <SegmentedControl
              size="sm"
              label={t("events.hiddenFilter")}
              value={showAll() ? "all" : "visible"}
              onChange={(value) => {
                showAll.set(value === "all");
                void events.start();
              }}
              options={[
                { value: "visible", title: t("events.visibleTab") },
                { value: "all", title: t("events.allTab") },
              ]}
            />
          }
        />
      }
    >
      <CollectionState
        status={events.status()}
        empty={
          <EmptyState
            icon="events"
            part="explore"
            title={t("events.emptyTitle")}
            sentence={rebuilding() ? t("events.rebuildingSentence") : t("events.emptyDescription")}
            action={<Button label={t("events.rebuild")} pending={rebuilding()} onPress={() => void rebuild()} />}
          />
        }
        error={{ message: events.failure(), onRetry: () => void events.start() }}
      >
        <TileList
          label={t("events.title")}
          testID="events-grid"
          minTile={240}
          itemHeight={(width) => (width * 3) / 4 + 44}
          each={events.items() ?? []}
          keyOf={(event) => event.event_id}
          hasMore={events.hasMore()}
          moreStatus={events.moreStatus()}
          onLoadMore={() => void events.more()}
        >
          {(event) => (
            <CoverTile
              aspect="4/3"
              onPress={() => props.navigate(`/collections/events/${event().event_id}`)}
              cover={() => <ContactSheet frames={event().frame_asset_ids ?? []} />}
              title={eventTitle(event(), effectiveLanguage(), undated())}
              caption={event().is_hidden ? t("events.hiddenBadge") : eventPlaces(event()) || undefined}
              countLabel={tn("events.assetCount", event().displayable_count ?? event().media_count ?? 0)}
            />
          )}
        </TileList>
      </CollectionState>
    </TablePage>
  );
}
