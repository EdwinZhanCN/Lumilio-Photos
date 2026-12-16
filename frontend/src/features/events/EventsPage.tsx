// web/'s Events index (first slice): Events by date, each opening its page,
// with Visible / All and Rebuild Events when there are none. Not yet here:
// the contact-sheet covers.
import { Image, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Badge, Button, Empty, Heading, Spinner } from "lumilio-ui";
import { SegmentedControl } from "lumilio-ui/controls";
import { assetUrls } from "../../lib/assets";
import { tn } from "../../lib/i18n";
import { effectiveLanguage } from "../../lib/preferences";
import { localizeAPIProblem } from "../../lib/problem";
import { toast } from "../../lib/toast";
import { listEvents, rebuildEvents } from "./api";
import { eventTitle, type EventSummary } from "./model";

export function EventsPage(props: { navigate: (path: string) => void }) {
  const events = signal<EventSummary[] | null>(null);
  const cursor = signal<string | undefined>(undefined);
  const failure = signal("");
  const showAll = signal(false);
  const rebuilding = signal(false);
  async function load(more = false) {
    try {
      const page = await listEvents(showAll(), more ? cursor() : "");
      events.set(more ? [...(events() ?? []), ...page.events] : page.events);
      cursor.set(page.nextCursor);
      failure.set("");
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("events.loadError")));
    }
  }
  void load();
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
    <View class="flex-1 gap-4">
      <View class="flex-row items-center gap-2">
        <View class="flex-1">
          <Heading level={1}>{t("events.title")}</Heading>
        </View>
        <SegmentedControl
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
      </View>
      {failure() ? (
        <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={() => void load()} />}>{failure()}</Alert>
      ) : events() === null ? (
        <Spinner label={t("common.loading")} />
      ) : events()!.length === 0 ? (
        <Empty
          icon="events"
          title={t("events.emptyTitle")}
          description={t("events.emptyDescription")}
          action={<Button label={t("events.rebuild")} disabled={rebuilding()} onPress={() => void rebuild()} />}
        />
      ) : (
        <View accessibilityLabel={t("events.title")} class="flex-row flex-wrap gap-4">
          {events()!.map((event) => (
            <View role="link" accessibilityLabel={eventTitle(event, effectiveLanguage(), undated())} onPress={() => props.navigate(`/collections/events/${event.event_id}`)} class="w-60 gap-1.5">
              <View class="h-40 w-60 overflow-hidden rounded-md bg-bg-sunken">
                {event.cover_asset_id ? <Image src={assetUrls.thumbnail(event.cover_asset_id, "medium")} accessibilityElementsHidden class="h-40 w-60" style={{ objectFit: "cover" }} /> : null}
              </View>
              <View class="flex-row items-center gap-2">
                <Text class="text-sm font-medium text-fg">{eventTitle(event, effectiveLanguage(), undated())}</Text>
                {event.is_hidden ? <Badge>{t("events.hiddenBadge")}</Badge> : null}
              </View>
              <Text class="text-xs text-fg-muted">{tn("events.assetCount", event.displayable_count ?? event.media_count ?? 0)}</Text>
            </View>
          ))}
        </View>
      )}
      {cursor() ? <Button variant="ghost" size="sm" label={t("collectionState.loadMore")} onPress={() => void load(true)} /> : null}
    </View>
  );
}
