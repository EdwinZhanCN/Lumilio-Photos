// web/'s Event correction dialogs: Merge Events (other Events into this one,
// reviewed then confirmed), Move to another Event (one Event), and Add assets
// (a picker over the library's wall).
import { computed, Scroll, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, SearchField, Spinner } from "lumilio-ui";
import { Checkbox, RadioList } from "lumilio-ui/controls";
import { ConfirmDialog, Dialog } from "lumilio-ui/overlays";
import { tn } from "../../lib/i18n";
import { effectiveLanguage } from "../../lib/preferences";
import { localizeAPIProblem } from "../../lib/problem";
import { toast } from "../../lib/toast";
import { AssetsWall, type Browse } from "../assets";
import { addToEvent, listEvents, mergeEvents } from "./api";
import { eventTitle, type EventSummary } from "./model";

/** web/'s EventPicker: every other Event, searched by title; one or several. */
function EventPicker(props: { excludeId: string; multi: boolean; selected: string[]; onChange: (ids: string[]) => void }) {
  const events = signal<EventSummary[] | null>(null);
  const failed = signal(false);
  const search = signal("");
  void listEvents(true).then((page) => events.set(page.events), () => failed.set(true));
  const titleOf = (event: EventSummary) => eventTitle(event, effectiveLanguage(), t("events.undated"));
  const options = computed(() => {
    const needle = search().trim().toLowerCase();
    return (events() ?? []).filter((event) => event.event_id !== props.excludeId && (!needle || titleOf(event).toLowerCase().includes(needle)));
  });
  return (
    <View class="gap-3">
      <SearchField label={t("events.picker.searchPlaceholder")} value={search()} onChange={(value) => search.set(value)} onSubmit={() => undefined} />
      {failed() ? (
        <Alert tone="danger">{t("events.picker.loadError")}</Alert>
      ) : events() === null ? (
        <Spinner label={t("common.loading")} />
      ) : options().length === 0 ? (
        <Text class="py-4 text-sm text-fg-muted">{t("events.picker.empty")}</Text>
      ) : props.multi ? (
        <Scroll class="max-h-72">
          <View role="group" accessibilityLabel={t("events.title")} class="gap-3">
            {options().map((event) => (
              <Checkbox
                label={titleOf(event)}
                checked={props.selected.includes(event.event_id)}
                onChange={(checked) => props.onChange(checked ? [...props.selected, event.event_id] : props.selected.filter((id) => id !== event.event_id))}
              />
            ))}
          </View>
        </Scroll>
      ) : (
        <RadioList
          label={t("events.title")}
          value={props.selected[0] ?? ""}
          onChange={(value) => props.onChange([value])}
          options={options().map((event) => ({ value: event.event_id, title: titleOf(event) }))}
        />
      )}
    </View>
  );
}

export function MergeEventsDialog(props: { eventId: string; title: string; onClose: () => void; onMerged: () => void }) {
  const selected = signal<string[]>([]);
  const confirming = signal(false);
  const failure = signal("");
  const merging = signal(false);
  async function merge() {
    if (merging()) return;
    merging.set(true);
    try {
      await mergeEvents([props.eventId, ...selected()], props.eventId);
      toast(tn("events.mergeSuccess", selected().length + 1), { tone: "success" });
      props.onMerged();
      props.onClose();
    } catch (error) {
      confirming.set(false);
      failure.set(localizeAPIProblem(error, t("events.mergeError")));
    } finally {
      merging.set(false);
    }
  }
  return (
    <>
      <Dialog
        open
        title={t("events.mergeTitle")}
        description={t("events.mergeDescription", { name: props.title })}
        onClose={props.onClose}
        footer={
          <View class="flex-row gap-2">
            <Button label={t("common.cancel")} onPress={props.onClose} />
            <Button variant="primary" label={t("events.mergeReview")} disabled={selected().length === 0} onPress={() => confirming.set(true)} />
          </View>
        }
      >
        <View class="gap-3">
          {failure() ? <Alert tone="danger">{failure()}</Alert> : null}
          <EventPicker excludeId={props.eventId} multi selected={selected()} onChange={(ids) => selected.set(ids)} />
        </View>
      </Dialog>
      <ConfirmDialog
        open={confirming()}
        title={tn("events.mergeConfirmTitle", selected().length, { name: props.title })}
        description={t("events.mergeConfirmMessage")}
        destructive
        pending={merging()}
        confirmLabel={t("events.mergeConfirm")}
        cancelLabel={t("common.cancel")}
        onConfirm={() => void merge()}
        onClose={() => confirming.set(false)}
      />
    </>
  );
}

export function MoveToEventDialog(props: { eventId: string; assetIds: string[]; onClose: () => void; onMoved: () => void }) {
  const target = signal<string[]>([]);
  const failure = signal("");
  async function move() {
    if (!target()[0]) return;
    try {
      await addToEvent(target()[0]!, props.assetIds);
      toast(tn("events.moveSuccess", props.assetIds.length), { tone: "success" });
      props.onMoved();
      props.onClose();
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("events.moveError")));
    }
  }
  return (
    <Dialog
      open
      title={t("events.moveTitle")}
      description={tn("events.moveDescription", props.assetIds.length)}
      onClose={props.onClose}
      footer={
        <View class="flex-row gap-2">
          <Button label={t("common.cancel")} onPress={props.onClose} />
          <Button variant="primary" label={t("events.moveConfirm")} disabled={!target()[0]} onPress={() => void move()} />
        </View>
      }
    >
      <View class="gap-3">
        {failure() ? <Alert tone="danger">{failure()}</Alert> : null}
        <EventPicker excludeId={props.eventId} multi={false} selected={target()} onChange={(ids) => target.set(ids)} />
      </View>
    </Dialog>
  );
}

/** web/'s EventAddMediaModal: the library's wall in selection, then Add selected assets. */
export function AddToEventDialog(props: { eventId: string; onClose: () => void; onAdded: () => void }) {
  const browse = signal<Browse | null>(null);
  const failure = signal("");
  // selection() is the reactive count; selectedItems() reads the timeline once.
  const count = () => browse()?.selection() ?? 0;
  async function add() {
    const ids = (browse()?.selectedItems() ?? []).map((item) => (item.type === "stack" ? item.representative.asset_id : item.asset.asset_id)).filter(Boolean) as string[];
    if (ids.length === 0) return;
    try {
      await addToEvent(props.eventId, ids);
      toast(tn("events.addMediaSuccess", ids.length), { tone: "success" });
      props.onAdded();
      props.onClose();
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("events.addMediaError")));
    }
  }
  return (
    <Dialog
      scrollBody={false}
      open
      title={t("events.addMediaPickerTitle")}
      onClose={props.onClose}
      footer={
        <View class="flex-row gap-2">
          <Button label={t("common.close")} onPress={props.onClose} />
          <Button variant="primary" label={t("events.addSelectedMedia")} disabled={count() === 0} onPress={() => void add()} />
        </View>
      }
    >
      <View class="h-112 w-160 gap-2">
        {failure() ? <Alert tone="danger">{failure()}</Alert> : null}
        <AssetsWall
          query={{ filter: { types: ["PHOTO", "VIDEO"] } }}
          onBrowse={(next) => {
            next.setSelecting(true);
            browse.set(next);
          }}
        />
      </View>
    </Dialog>
  );
}
