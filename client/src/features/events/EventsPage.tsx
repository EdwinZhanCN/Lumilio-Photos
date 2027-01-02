// web/'s Events index (first slice): Events by date, each opening its page,
// the next page loading as the end nears, with Visible / All and Rebuild
// Events when there are none. An Event's cover is its contact sheet, over its
// dates and the places it was photographed at.
import { signal, untracked } from "nsh";
import { t } from "nsh/i18n";
import { Button } from "lumilio-ui";
import { PageHeader, TablePage } from "../../components/page";
import { CollectionState, CoverTile, EmptyState, TileList, type CollectionStatus } from "../../components/collection";
import { SegmentedControl } from "lumilio-ui/controls";
import { tn } from "../../lib/i18n";
import { onLibraryChange } from "../../lib/libraryVersion";
import { effectiveLanguage } from "../../lib/preferences";
import { localizeAPIProblem } from "../../lib/problem";
import { toast } from "../../lib/toast";
import { EVENTS_PAGE, listEvents, rebuildEvents } from "./api";
import { ContactSheet } from "./ContactSheet";
import { eventPlaces, eventTitle, type EventSummary } from "./model";

export function EventsPage(props: { navigate: (path: string) => void }) {
  const events = signal<EventSummary[] | null>(null);
  const cursor = signal<string | undefined>(undefined);
  const total = signal<number | undefined>(undefined);
  const failure = signal("");
  const showAll = signal(false);
  const rebuilding = signal(false);
  const loadingMore = signal(false);
  const moreFailed = signal(false);
  // Only the latest list counts: Visible / All supersedes a page in flight.
  let generation = 0;
  /** One page, or from the start as many as `count`. */
  async function load(more = false, count = EVENTS_PAGE) {
    const mine = more ? generation : ++generation;
    if (more) loadingMore.set(true);
    try {
      const all = showAll();
      const page = await listEvents(all, more ? cursor() : "", count);
      while (mine === generation && page.events.length < count && page.nextCursor) {
        const next = await listEvents(all, page.nextCursor, count - page.events.length);
        page.events.push(...next.events);
        page.nextCursor = next.nextCursor;
      }
      if (mine !== generation) return;
      events.set(more ? [...(events() ?? []), ...page.events] : page.events);
      cursor.set(page.nextCursor);
      total.set(page.total);
      failure.set("");
      moreFailed.set(false);
    } catch (error) {
      if (mine !== generation) return;
      // A next page that failed waits for Retry at the end of the list; the Events loaded stay.
      if (more) moreFailed.set(true);
      else failure.set(localizeAPIProblem(error, t("events.loadError")));
    } finally {
      if (mine === generation) loadingMore.set(false);
    }
  }
  // Untracked: the body runs once, and `load` reads Visible / All.
  untracked(() => void load());
  // The pages loaded, and the next one where it was on its way.
  onLibraryChange(() => void load(false, Math.max(EVENTS_PAGE, (events()?.length ?? 0) + (loadingMore() ? EVENTS_PAGE : 0))));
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
  const status = (): CollectionStatus => (failure() && !events()?.length ? "error" : events() === null ? "loading" : events()!.length === 0 ? "empty" : "ready");
  return (
    <TablePage
      header={
        <PageHeader
          title={t("events.title")}
          count={status() === "ready" ? total() : undefined}
          actions={
            <SegmentedControl
              size="sm"
              label={t("events.hiddenFilter")}
              value={showAll() ? "all" : "visible"}
              onChange={(value) => {
                showAll.set(value === "all");
                void load();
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
        status={status()}
        empty={
          <EmptyState
            icon="events"
            part="explore"
            title={t("events.emptyTitle")}
            sentence={rebuilding() ? t("events.rebuildingSentence") : t("events.emptyDescription")}
            action={<Button label={t("events.rebuild")} pending={rebuilding()} onPress={() => void rebuild()} />}
          />
        }
        error={{ message: failure(), onRetry: () => void load() }}
      >
        <TileList
          label={t("events.title")}
          testID="events-grid"
          minTile={240}
          itemHeight={(width) => (width * 3) / 4 + 44}
          each={events() ?? []}
          keyOf={(event) => event.event_id}
          hasMore={Boolean(cursor())}
          moreStatus={loadingMore() ? "pending" : moreFailed() ? "error" : "idle"}
          onLoadMore={() => void load(true)}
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
